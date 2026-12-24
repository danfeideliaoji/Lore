package main

import (
	"context"
	"database/sql"
	"fmt"
	"net"
	"os"
	"os/signal"
	"syscall"

	"task-platform/internal/config"
	"task-platform/internal/domain"
	"task-platform/internal/example/debugsleep"
	"task-platform/internal/example/fulfillment"
	"task-platform/internal/lifecycle"
	"task-platform/internal/logging"
	"task-platform/internal/observability"
	"task-platform/internal/worker"

	_ "github.com/go-sql-driver/mysql"
)

func main() {
	cfg, err := config.Load()
	if err != nil {
		fmt.Fprintf(os.Stderr, "load configuration: %v\n", err)
		os.Exit(1)
	}
	logger := logging.New(os.Stdout, cfg.LogLevel)
	if err := cfg.ValidateWorker(); err != nil {
		logger.Error("invalid worker configuration", "component", "worker", "error", err)
		os.Exit(1)
	}
	shutdownTracing, err := observability.ConfigureTracing(context.Background(), "task-platform-worker", cfg.OTLPEndpoint)
	if err != nil {
		logger.Error("configure tracing", "component", "worker", "error", err)
		os.Exit(1)
	}
	defer shutdownTracing(context.Background())
	ctx, stop := signal.NotifyContext(context.Background(), os.Interrupt, syscall.SIGTERM)
	defer stop()
	runtimeContext, cancelRuntime := context.WithCancel(ctx)
	defer cancelRuntime()
	startup, cancelStartup := context.WithTimeout(ctx, cfg.ShutdownTimeout)
	defer cancelStartup()
	client, err := worker.Dial(startup, cfg.CoordinatorAddress, cfg.TLSClientCertFile, cfg.TLSClientKeyFile, cfg.TLSCoordinatorCAFile, cfg.RPCTimeout)
	if err != nil {
		logger.Error("connect to coordinator", "component", "worker", "error", err)
		os.Exit(1)
	}
	handlers, closeHandlers, err := registerHandlers(startup, cfg)
	if err != nil {
		_ = client.Close()
		logger.Error("register task handlers", "component", "worker", "error", err)
		os.Exit(1)
	}
	registry := observability.NewRegistry()
	runtime, err := worker.New(client, worker.Config{
		Concurrency:     cfg.WorkerConcurrency,
		PollInterval:    cfg.WorkerPollInterval,
		LeaseDuration:   cfg.LeaseDuration,
		RenewInterval:   cfg.RenewInterval,
		RPCTimeout:      cfg.RPCTimeout,
		Handlers:        handlers,
		HandlerObserver: registry,
	})
	if err != nil {
		closeHandlers()
		_ = client.Close()
		logger.Error("create worker", "component", "worker", "error", err)
		os.Exit(1)
	}
	registry.SetActiveTaskSource(runtime)
	var background *lifecycle.Group
	metricsListener, err := net.Listen("tcp", cfg.MetricsListenAddress)
	if err != nil {
		logger.Warn("metrics endpoint disabled", "component", "worker", "error", err)
	} else {
		background = lifecycle.Start(runtimeContext, func(ctx context.Context) error {
			return observability.Serve(ctx, metricsListener, registry)
		})
		logger.Info("metrics endpoint started", "component", "worker", "listen_address", metricsListener.Addr().String())
	}
	logger.Info("service started", "component", "worker", "concurrency", cfg.WorkerConcurrency)
	if err := runtime.Run(runtimeContext); err != nil {
		closeHandlers()
		logger.Error("service stopped with error", "component", "worker", "error", err)
		os.Exit(1)
	}
	closeHandlers()
	cancelRuntime()
	if background != nil {
		background.Stop()
		for _, err := range background.Wait() {
			logger.Warn("background task stopped with error", "component", "worker", "error", err)
		}
	}
	logger.Info("service stopped", "component", "worker")
}

// echo is an explicit development handler. It does not execute supplied code.
func echo(_ context.Context, task domain.Task) ([]byte, error) {
	return append([]byte(nil), task.Payload...), nil
}

type fulfillmentStoreOpener func(context.Context, string) (fulfillment.Store, func(), error)

func registerHandlers(ctx context.Context, cfg config.Config) (map[string]worker.Handler, func(), error) {
	return registerHandlersWith(ctx, cfg, openFulfillmentStore)
}

func registerHandlersWith(ctx context.Context, cfg config.Config, openStore fulfillmentStoreOpener) (map[string]worker.Handler, func(), error) {
	handlers := map[string]worker.Handler{
		"debug.sleep.v1": debugsleep.New(nil),
		"echo":           echo,
	}
	if cfg.FulfillmentMySQLDSN == "" {
		return handlers, func() {}, nil
	}
	if openStore == nil {
		return nil, func() {}, fmt.Errorf("fulfillment store opener is required")
	}
	store, closeStore, err := openStore(ctx, cfg.FulfillmentMySQLDSN)
	if err != nil {
		return nil, func() {}, err
	}
	handler, err := fulfillment.NewHandler(store)
	if err != nil {
		closeStore()
		return nil, func() {}, fmt.Errorf("create fulfillment handler: %w", err)
	}
	handlers["order.fulfill.v1"] = handler
	return handlers, closeStore, nil
}

func openFulfillmentStore(ctx context.Context, dsn string) (fulfillment.Store, func(), error) {
	if dsn == "" {
		return nil, func() {}, fmt.Errorf("fulfillment MySQL DSN is required")
	}
	db, err := sql.Open("mysql", dsn)
	if err != nil {
		return nil, func() {}, fmt.Errorf("open fulfillment MySQL: %w", err)
	}
	if err := db.PingContext(ctx); err != nil {
		_ = db.Close()
		return nil, func() {}, fmt.Errorf("ping fulfillment MySQL: %w", err)
	}
	store, err := fulfillment.NewMySQLStore(db)
	if err != nil {
		_ = db.Close()
		return nil, func() {}, fmt.Errorf("create fulfillment store: %w", err)
	}
	return store, func() { _ = db.Close() }, nil
}
