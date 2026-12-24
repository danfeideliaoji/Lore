package main

import (
	"context"
	"crypto/tls"
	"database/sql"
	"errors"
	"fmt"
	"log/slog"
	"net"
	"os"
	"os/signal"
	"syscall"
	"time"

	_ "github.com/go-sql-driver/mysql"
	redisclient "github.com/redis/go-redis/v9"
	googlegrpc "google.golang.org/grpc"

	"task-platform/internal/config"
	"task-platform/internal/coordinator"
	"task-platform/internal/domain"
	"task-platform/internal/lifecycle"
	"task-platform/internal/logging"
	"task-platform/internal/observability"
	"task-platform/internal/schedule"
	scheduleredis "task-platform/internal/schedule/redis"
	storage "task-platform/internal/storage/mysql"
	transport "task-platform/internal/transport/grpc"
)

const redisDueTaskKey = "task-platform:due"

func main() {
	cfg, err := config.Load()
	if err != nil {
		fmt.Fprintf(os.Stderr, "load configuration: %v\n", err)
		os.Exit(1)
	}
	logger := logging.New(os.Stdout, cfg.LogLevel)
	ctx, stop := signal.NotifyContext(context.Background(), os.Interrupt, syscall.SIGTERM)
	defer stop()

	if err := run(ctx, cfg, logger); err != nil {
		logger.Error("service stopped with error", "component", "coordinator", "error", err)
		os.Exit(1)
	}
	logger.Info("service stopped", "component", "coordinator")
}

func run(ctx context.Context, cfg config.Config, logger *slog.Logger) error {
	return runWithDependencies(ctx, cfg, logger, sql.Open, transport.LoadServerTLSConfig, net.Listen)
}

func runWithDependencies(
	ctx context.Context,
	cfg config.Config,
	logger *slog.Logger,
	openDatabase func(string, string) (*sql.DB, error),
	loadTLS func(string, string, string) (*tls.Config, error),
	listen func(string, string) (net.Listener, error),
) error {
	if err := cfg.ValidateCoordinator(); err != nil {
		return fmt.Errorf("validate coordinator configuration: %w", err)
	}
	shutdownTracing, err := observability.ConfigureTracing(ctx, "task-platform-coordinator", cfg.OTLPEndpoint)
	if err != nil {
		return fmt.Errorf("configure tracing: %w", err)
	}
	defer shutdownTracing(context.Background())
	tlsConfig, err := loadTLS(cfg.TLSServerCertFile, cfg.TLSServerKeyFile, cfg.TLSClientCAFile)
	if err != nil {
		return fmt.Errorf("load RPC TLS configuration: %w", err)
	}
	db, err := openDatabase("mysql", cfg.MySQLDSN)
	if err != nil {
		return fmt.Errorf("open MySQL: %w", err)
	}
	defer db.Close()
	repository, err := storage.NewRepository(db, storage.Limits{
		MaxPayloadBytes: cfg.MaxPayloadBytes,
		MaxResultBytes:  cfg.MaxResultBytes,
		MaxErrorBytes:   cfg.MaxErrorBytes,
	})
	if err != nil {
		return fmt.Errorf("create task repository: %w", err)
	}
	startup, cancel := context.WithTimeout(ctx, cfg.ShutdownTimeout)
	defer cancel()
	if err := repository.Ping(startup); err != nil {
		return err
	}
	redisConnection := redisclient.NewClient(&redisclient.Options{Addr: cfg.RedisAddress})
	defer redisConnection.Close()
	index, err := scheduleredis.New(redisConnection, redisDueTaskKey, cfg.RedisOperationTimeout)
	if err != nil {
		return fmt.Errorf("create schedule projection: %w", err)
	}
	projection := schedule.Projection{Index: index}
	projectedStore := coordinator.NewProjectingStore(repository, projection, func(err error) {
		logger.Warn("schedule projection failed", "error", err)
	})
	jitter, err := domain.NewUniformJitter(coordinator.CryptoRandomSource{})
	if err != nil {
		return fmt.Errorf("create retry jitter: %w", err)
	}
	registry := observability.NewRegistry()
	service := coordinator.NewService(projectedStore, systemClock{}, coordinator.CryptoIDGenerator{}, domain.RetryPolicy{
		BaseBackoff: cfg.RetryBaseBackoff,
		MaxBackoff:  cfg.RetryMaxBackoff,
	}, jitter)
	observedService := coordinator.NewObservedService(service, newCoordinatorObserver(logger, registry))
	stateCollector, err := observability.NewStateCollector(repository, registry, cfg.MetricsCollectionInterval, func(err error) {
		logger.Warn("task state metrics collection failed", "component", "coordinator", "error", err)
	})
	if err != nil {
		return fmt.Errorf("create task state metrics collector: %w", err)
	}
	scanner, err := coordinator.NewExpiryScanner(repository, systemClock{}, domain.RetryPolicy{
		BaseBackoff: cfg.RetryBaseBackoff,
		MaxBackoff:  cfg.RetryMaxBackoff,
	}, jitter, cfg.LeaseExpiryScanInterval, cfg.LeaseExpiryScanLimit)
	if err != nil {
		return fmt.Errorf("create lease expiry scanner: %w", err)
	}
	recovery, err := coordinator.NewRecovery(repository, projection, cfg.RecoveryScanLimit)
	if err != nil {
		return fmt.Errorf("create schedule recovery: %w", err)
	}
	recoveryScanner, err := coordinator.NewRecoveryScanner(recovery, cfg.RecoveryScanInterval, func(err error) {
		logger.Warn("schedule recovery failed", "error", err)
	})
	if err != nil {
		return fmt.Errorf("create schedule recovery scanner: %w", err)
	}
	runtimeContext, cancelRuntime := context.WithCancel(ctx)
	backgroundTasks := []lifecycle.Task{scanner.Run, recoveryScanner.Run, stateCollector.Run}
	metricsListener, err := net.Listen("tcp", cfg.MetricsListenAddress)
	if err != nil {
		logger.Warn("metrics endpoint disabled", "component", "coordinator", "error", err)
	} else {
		backgroundTasks = append(backgroundTasks, func(ctx context.Context) error {
			return observability.Serve(ctx, metricsListener, registry)
		})
		logger.Info("metrics endpoint started", "component", "coordinator", "listen_address", metricsListener.Addr().String())
	}
	background := lifecycle.Start(runtimeContext, backgroundTasks...)
	defer func() {
		cancelRuntime()
		background.Stop()
		for _, err := range background.Wait() {
			logger.Warn("background task stopped with error", "component", "coordinator", "error", err)
		}
	}()
	listener, err := listen("tcp", cfg.GRPCListenAddress)
	if err != nil {
		return fmt.Errorf("listen on %s: %w", cfg.GRPCListenAddress, err)
	}
	defer listener.Close()
	server, err := transport.NewServingServer(tlsConfig, observedService, cfg.MaxReceiveBytes, cfg.MaxConcurrentRPCs)
	if err != nil {
		return fmt.Errorf("create RPC server: %w", err)
	}
	serveErrors := make(chan error, 1)
	go func() { serveErrors <- server.Serve(listener) }()

	logger.Info("service started", "component", "coordinator", "listen_address", listener.Addr().String(), "shutdown_timeout", cfg.ShutdownTimeout)
	select {
	case err := <-serveErrors:
		if errors.Is(err, googlegrpc.ErrServerStopped) {
			return nil
		}
		return fmt.Errorf("serve RPC: %w", err)
	case <-ctx.Done():
		gracefulStop(server, cfg.ShutdownTimeout)
		if err := <-serveErrors; err != nil && !errors.Is(err, googlegrpc.ErrServerStopped) {
			return fmt.Errorf("stop RPC server: %w", err)
		}
		return nil
	}
}

// systemClock is the production adapter for coordinator.Clock.
type systemClock struct{}

func (systemClock) Now() time.Time { return time.Now().UTC() }

type coordinatorObserver struct {
	logger   *slog.Logger
	registry *observability.Registry
}

func newCoordinatorObserver(logger *slog.Logger, registry *observability.Registry) coordinator.TaskObserver {
	return coordinatorObserver{logger: logger, registry: registry}
}

func (o coordinatorObserver) TaskOperation(operation string, task domain.Task) {
	o.registry.RecordTaskOperation(operation, task.State)
	if operation == "acquire" && task.Attempt == 1 && !task.CreatedAt.IsZero() && !task.UpdatedAt.Before(task.CreatedAt) {
		o.registry.ObserveScheduleDelay(task.UpdatedAt.Sub(task.CreatedAt))
	}
	o.logger.Info("task operation committed", "component", "coordinator", "operation", operation, "state", task.State, "attempt", task.Attempt, "fencing_token", task.FencingToken)
}

func (o coordinatorObserver) LeaseRejected() {
	o.registry.RecordLeaseRejected()
	o.logger.Warn("current lease rejected", "component", "coordinator")
}

func gracefulStop(server *googlegrpc.Server, timeout time.Duration) {
	done := make(chan struct{})
	go func() {
		server.GracefulStop()
		close(done)
	}()
	timer := time.NewTimer(timeout)
	defer timer.Stop()
	select {
	case <-done:
	case <-timer.C:
		server.Stop()
		<-done
	}
}
