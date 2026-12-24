package main

import (
	"context"
	"crypto/tls"
	"database/sql"
	"database/sql/driver"
	"errors"
	"io"
	"log/slog"
	"net"
	"testing"
	"time"

	"task-platform/internal/config"
)

func TestRunWithDependenciesStopsOnParentCancellation(t *testing.T) {
	ctx, cancel := context.WithCancel(t.Context())
	defer cancel()
	db := sql.OpenDB(testConnector{})
	listenerReady := make(chan net.Listener, 1)
	result := make(chan error, 1)
	cfg := validCoordinatorConfig()
	go func() {
		result <- runWithDependencies(ctx, cfg, slog.New(slog.NewJSONHandler(io.Discard, nil)), func(string, string) (*sql.DB, error) {
			return db, nil
		}, func(string, string, string) (*tls.Config, error) {
			return &tls.Config{MinVersion: tls.VersionTLS13}, nil
		}, func(network, address string) (net.Listener, error) {
			listener, err := net.Listen(network, address)
			if err == nil {
				listenerReady <- listener
			}
			return listener, err
		})
	}()

	select {
	case <-listenerReady:
		cancel()
	case err := <-result:
		t.Fatalf("runWithDependencies() returned before serving: %v", err)
	case <-time.After(time.Second):
		t.Fatal("Coordinator did not start listening")
	}
	select {
	case err := <-result:
		if err != nil {
			t.Fatalf("runWithDependencies() error = %v, want nil", err)
		}
	case <-time.After(time.Second):
		t.Fatal("Coordinator did not stop within the shutdown bound")
	}
}

func TestRunWithDependenciesRejectsTLSBeforeListening(t *testing.T) {
	cfg := validCoordinatorConfig()
	calledListen := false
	err := runWithDependencies(t.Context(), cfg, slog.New(slog.NewJSONHandler(io.Discard, nil)), func(string, string) (*sql.DB, error) {
		t.Fatal("database opened before TLS configuration was accepted")
		return nil, nil
	}, func(string, string, string) (*tls.Config, error) {
		return nil, errors.New("invalid certificate")
	}, func(string, string) (net.Listener, error) {
		calledListen = true
		return nil, nil
	})
	if err == nil {
		t.Fatal("runWithDependencies() error = nil, want TLS load error")
	}
	if calledListen {
		t.Fatal("Coordinator listened after TLS loading failed")
	}
}

func TestRunWithDependenciesContinuesWhenMetricsListenerIsUnavailable(t *testing.T) {
	occupied, err := net.Listen("tcp", "127.0.0.1:0")
	if err != nil {
		t.Fatal(err)
	}
	defer occupied.Close()
	ctx, cancel := context.WithCancel(t.Context())
	defer cancel()
	db := sql.OpenDB(testConnector{})
	cfg := validCoordinatorConfig()
	cfg.MetricsListenAddress = occupied.Addr().String()
	started := make(chan struct{}, 1)
	done := make(chan error, 1)
	go func() {
		done <- runWithDependencies(ctx, cfg, slog.New(slog.NewJSONHandler(io.Discard, nil)), func(string, string) (*sql.DB, error) {
			return db, nil
		}, func(string, string, string) (*tls.Config, error) {
			return &tls.Config{MinVersion: tls.VersionTLS13}, nil
		}, func(network, address string) (net.Listener, error) {
			listener, err := net.Listen(network, address)
			if err == nil {
				started <- struct{}{}
			}
			return listener, err
		})
	}()
	select {
	case <-started:
		cancel()
	case err := <-done:
		t.Fatalf("runWithDependencies() returned before serving with unavailable metrics listener: %v", err)
	case <-time.After(time.Second):
		t.Fatal("Coordinator did not start with unavailable metrics listener")
	}
	if err := <-done; err != nil {
		t.Fatalf("runWithDependencies() error = %v, want nil", err)
	}
}

func validCoordinatorConfig() config.Config {
	return config.Config{
		ShutdownTimeout:           time.Second,
		MaxPayloadBytes:           1024,
		MaxResultBytes:            1024,
		MaxErrorBytes:             1024,
		MySQLDSN:                  "test-dsn",
		GRPCListenAddress:         "127.0.0.1:0",
		MaxReceiveBytes:           1024,
		MaxConcurrentRPCs:         1,
		LeaseDuration:             time.Second,
		RetryBaseBackoff:          time.Second,
		RetryMaxBackoff:           time.Second,
		LeaseExpiryScanInterval:   time.Second,
		LeaseExpiryScanLimit:      1,
		RedisAddress:              "127.0.0.1:1",
		RecoveryScanInterval:      time.Second,
		RecoveryScanLimit:         1,
		RedisOperationTimeout:     time.Millisecond,
		MetricsListenAddress:      "127.0.0.1:0",
		MetricsCollectionInterval: time.Second,
		TLSServerCertFile:         "server.crt",
		TLSServerKeyFile:          "server.key",
		TLSClientCAFile:           "ca.crt",
	}
}

type testConnector struct{}

func (testConnector) Connect(context.Context) (driver.Conn, error) { return testConnection{}, nil }
func (testConnector) Driver() driver.Driver                        { return testDriver{} }

type testDriver struct{}

func (testDriver) Open(string) (driver.Conn, error) { return testConnection{}, nil }

type testConnection struct{}

func (testConnection) Prepare(string) (driver.Stmt, error) { return nil, errors.New("not implemented") }
func (testConnection) Close() error                        { return nil }
func (testConnection) Begin() (driver.Tx, error)           { return nil, errors.New("not implemented") }
func (testConnection) Ping(context.Context) error          { return nil }
