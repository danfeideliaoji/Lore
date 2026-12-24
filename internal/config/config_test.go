package config

import (
	"log/slog"
	"strings"
	"testing"
	"time"
)

func TestLoadUsesSafeDefaults(t *testing.T) {
	cfg, err := LoadFromEnv(envLookup(nil))
	if err != nil {
		t.Fatalf("LoadFromEnv() error = %v", err)
	}

	if cfg.LogLevel != slog.LevelInfo {
		t.Errorf("LogLevel = %v, want %v", cfg.LogLevel, slog.LevelInfo)
	}
	if cfg.ShutdownTimeout != 10*time.Second {
		t.Errorf("ShutdownTimeout = %v, want %v", cfg.ShutdownTimeout, 10*time.Second)
	}
	if cfg.MaxPayloadBytes != 1<<20 || cfg.MaxResultBytes != 1<<20 || cfg.MaxErrorBytes != 1<<20 {
		t.Fatalf("size limits = payload %d, result %d, error %d; want 1048576 each", cfg.MaxPayloadBytes, cfg.MaxResultBytes, cfg.MaxErrorBytes)
	}
}

func TestLoadReadsEnvironment(t *testing.T) {
	values := map[string]string{
		"TASK_PLATFORM_LOG_LEVEL":            "debug",
		"TASK_PLATFORM_SHUTDOWN_TIMEOUT":     "3s",
		"TASK_PLATFORM_MAX_PAYLOAD_BYTES":    "2048",
		"TASK_PLATFORM_MAX_RESULT_BYTES":     "4096",
		"TASK_PLATFORM_MAX_ERROR_BYTES":      "1024",
		"TASK_PLATFORM_MYSQL_DSN":            "root:secret@tcp(mysql:3306)/task_platform?parseTime=true&loc=UTC",
		"TASK_PLATFORM_GRPC_LISTEN_ADDR":     ":9443",
		"TASK_PLATFORM_MAX_RECEIVE_BYTES":    "8192",
		"TASK_PLATFORM_MAX_CONCURRENT_RPCS":  "8",
		"TASK_PLATFORM_LEASE_DURATION":       "45s",
		"TASK_PLATFORM_RETRY_BASE_BACKOFF":   "2s",
		"TASK_PLATFORM_RETRY_MAX_BACKOFF":    "30s",
		"TASK_PLATFORM_TLS_SERVER_CERT_FILE": "/certs/server.crt",
		"TASK_PLATFORM_TLS_SERVER_KEY_FILE":  "/certs/server.key",
		"TASK_PLATFORM_TLS_CLIENT_CA_FILE":   "/certs/ca.crt",
		"TASK_PLATFORM_OTLP_ENDPOINT":        "  collector:4317  ",
	}
	cfg, err := LoadFromEnv(envLookup(values))
	if err != nil {
		t.Fatalf("LoadFromEnv() error = %v", err)
	}

	if cfg.LogLevel != slog.LevelDebug {
		t.Errorf("LogLevel = %v, want %v", cfg.LogLevel, slog.LevelDebug)
	}
	if cfg.ShutdownTimeout != 3*time.Second {
		t.Errorf("ShutdownTimeout = %v, want %v", cfg.ShutdownTimeout, 3*time.Second)
	}
	if cfg.MaxPayloadBytes != 2048 || cfg.MaxResultBytes != 4096 || cfg.MaxErrorBytes != 1024 {
		t.Fatalf("size limits = payload %d, result %d, error %d; want 2048, 4096, 1024", cfg.MaxPayloadBytes, cfg.MaxResultBytes, cfg.MaxErrorBytes)
	}
	if cfg.MySQLDSN == "" || cfg.GRPCListenAddress != ":9443" || cfg.MaxReceiveBytes != 8192 || cfg.MaxConcurrentRPCs != 8 {
		t.Fatalf("runtime connection limits = %#v, want configured values", cfg)
	}
	if cfg.LeaseDuration != 45*time.Second || cfg.RetryBaseBackoff != 2*time.Second || cfg.RetryMaxBackoff != 30*time.Second {
		t.Fatalf("runtime durations = %#v, want configured values", cfg)
	}
	if cfg.TLSServerCertFile != "/certs/server.crt" || cfg.TLSServerKeyFile != "/certs/server.key" || cfg.TLSClientCAFile != "/certs/ca.crt" {
		t.Fatalf("runtime TLS files = %#v, want configured values", cfg)
	}
	if cfg.OTLPEndpoint != "collector:4317" {
		t.Fatalf("OTLPEndpoint = %q, want trimmed collector endpoint", cfg.OTLPEndpoint)
	}
}

func TestLoadReadsOptionalFulfillmentMySQLDSN(t *testing.T) {
	cfg, err := LoadFromEnv(envLookup(map[string]string{
		"TASK_PLATFORM_FULFILLMENT_MYSQL_DSN": "  user:pass@tcp(mysql:3306)/business?parseTime=true&loc=UTC  ",
	}))
	if err != nil {
		t.Fatalf("LoadFromEnv() error = %v", err)
	}
	if cfg.FulfillmentMySQLDSN != "user:pass@tcp(mysql:3306)/business?parseTime=true&loc=UTC" {
		t.Fatalf("FulfillmentMySQLDSN = %q, want trimmed DSN", cfg.FulfillmentMySQLDSN)
	}
	if err := cfg.ValidateWorker(); err == nil {
		t.Fatal("ValidateWorker() error = nil, want missing required Worker TLS configuration error unrelated to optional fulfillment DSN")
	}
}

func TestCoordinatorConfigRejectsMissingRequiredRuntimeValues(t *testing.T) {
	cfg, err := LoadFromEnv(envLookup(nil))
	if err != nil {
		t.Fatalf("LoadFromEnv() error = %v", err)
	}
	if err := cfg.ValidateCoordinator(); err == nil {
		t.Fatal("ValidateCoordinator() error = nil, want missing MySQL and TLS configuration error")
	}
}

func TestLoadRejectsInvalidRPCConfiguration(t *testing.T) {
	for environment, value := range map[string]string{
		"TASK_PLATFORM_MAX_RECEIVE_BYTES":   "0",
		"TASK_PLATFORM_MAX_CONCURRENT_RPCS": "-1",
		"TASK_PLATFORM_LEASE_DURATION":      "0s",
		"TASK_PLATFORM_RETRY_BASE_BACKOFF":  "-1s",
		"TASK_PLATFORM_RETRY_MAX_BACKOFF":   "nonsense",
	} {
		t.Run(environment, func(t *testing.T) {
			_, err := LoadFromEnv(envLookup(map[string]string{environment: value}))
			if err == nil || !strings.Contains(err.Error(), environment) {
				t.Fatalf("LoadFromEnv() error = %v, want named invalid RPC setting", err)
			}
		})
	}

	config := validCoordinatorConfig()
	config.RetryBaseBackoff = 2 * time.Second
	config.RetryMaxBackoff = time.Second
	if err := config.ValidateCoordinator(); err == nil {
		t.Fatal("ValidateCoordinator() error = nil, want retry max below base rejection")
	}
}

func TestCoordinatorConfigRejectsInvalidRecoverySettings(t *testing.T) {
	valid := validCoordinatorConfig()
	if err := valid.ValidateCoordinator(); err != nil {
		t.Fatalf("ValidateCoordinator() error = %v, want nil", err)
	}
	for _, test := range []struct {
		name   string
		mutate func(*Config)
	}{
		{name: "redis address", mutate: func(c *Config) { c.RedisAddress = "redis" }},
		{name: "recovery interval", mutate: func(c *Config) { c.RecoveryScanInterval = 0 }},
		{name: "recovery limit", mutate: func(c *Config) { c.RecoveryScanLimit = 0 }},
		{name: "Redis operation timeout", mutate: func(c *Config) { c.RedisOperationTimeout = 0 }},
		{name: "metrics address", mutate: func(c *Config) { c.MetricsListenAddress = "metrics" }},
		{name: "metrics collection interval", mutate: func(c *Config) { c.MetricsCollectionInterval = 0 }},
	} {
		t.Run(test.name, func(t *testing.T) {
			invalid := valid
			test.mutate(&invalid)
			if err := invalid.ValidateCoordinator(); err == nil {
				t.Fatal("ValidateCoordinator() error = nil, want invalid recovery configuration error")
			}
		})
	}
}

func TestValidateWorkerRejectsInvalidLeaseRelationship(t *testing.T) {
	valid := validWorkerConfig()
	valid.RenewInterval = 11 * time.Second
	if err := valid.ValidateWorker(); err == nil {
		t.Fatal("ValidateWorker() error = nil, want renewal interval over one-third of lease duration rejection")
	}
	valid.RenewInterval = 10 * time.Second
	if err := valid.ValidateWorker(); err != nil {
		t.Fatalf("ValidateWorker() error = %v, want nil", err)
	}
	for _, field := range []string{"CoordinatorAddress", "TLSClientCertFile", "TLSClientKeyFile", "TLSCoordinatorCAFile"} {
		t.Run(field, func(t *testing.T) {
			invalid := valid
			switch field {
			case "CoordinatorAddress":
				invalid.CoordinatorAddress = ""
			case "TLSClientCertFile":
				invalid.TLSClientCertFile = ""
			case "TLSClientKeyFile":
				invalid.TLSClientKeyFile = ""
			case "TLSCoordinatorCAFile":
				invalid.TLSCoordinatorCAFile = ""
			}
			if err := invalid.ValidateWorker(); err == nil {
				t.Fatalf("ValidateWorker() error = nil, want %s requirement", field)
			}
		})
	}
}

func TestLoadRejectsInvalidSizeLimits(t *testing.T) {
	for _, environment := range []string{
		"TASK_PLATFORM_MAX_PAYLOAD_BYTES",
		"TASK_PLATFORM_MAX_RESULT_BYTES",
		"TASK_PLATFORM_MAX_ERROR_BYTES",
	} {
		for _, value := range []string{"0", "-1", "many"} {
			t.Run(environment+"="+value, func(t *testing.T) {
				_, err := LoadFromEnv(envLookup(map[string]string{environment: value}))
				if err == nil || !strings.Contains(err.Error(), environment) {
					t.Fatalf("LoadFromEnv() error = %v, want named size-limit error", err)
				}
			})
		}
	}
}

func TestLoadRejectsInvalidLogLevel(t *testing.T) {
	_, err := LoadFromEnv(envLookup(map[string]string{"TASK_PLATFORM_LOG_LEVEL": "verbose"}))
	if err == nil || !strings.Contains(err.Error(), "TASK_PLATFORM_LOG_LEVEL") {
		t.Fatalf("LoadFromEnv() error = %v, want named log-level error", err)
	}
}

func TestLoadRejectsNonPositiveShutdownTimeout(t *testing.T) {
	for _, value := range []string{"0s", "-1s"} {
		t.Run(value, func(t *testing.T) {
			_, err := LoadFromEnv(envLookup(map[string]string{"TASK_PLATFORM_SHUTDOWN_TIMEOUT": value}))
			if err == nil || !strings.Contains(err.Error(), "TASK_PLATFORM_SHUTDOWN_TIMEOUT") {
				t.Fatalf("LoadFromEnv() error = %v, want named timeout error", err)
			}
		})
	}
}

func TestValidAddressAcceptsAllInterfaceListener(t *testing.T) {
	if !validAddress(":9090") {
		t.Fatal("validAddress(\":9090\") = false, want a valid all-interface listener")
	}
}

func envLookup(values map[string]string) func(string) (string, bool) {
	return func(key string) (string, bool) {
		value, ok := values[key]
		return value, ok
	}
}

func validCoordinatorConfig() Config {
	return Config{
		MySQLDSN:                  "test-dsn",
		GRPCListenAddress:         ":8443",
		MaxReceiveBytes:           1,
		MaxConcurrentRPCs:         1,
		LeaseDuration:             time.Second,
		RetryBaseBackoff:          time.Second,
		RetryMaxBackoff:           time.Second,
		LeaseExpiryScanInterval:   time.Second,
		LeaseExpiryScanLimit:      1,
		RedisAddress:              "redis:6379",
		RecoveryScanInterval:      time.Second,
		RecoveryScanLimit:         1,
		RedisOperationTimeout:     time.Second,
		MetricsListenAddress:      "127.0.0.1:9090",
		MetricsCollectionInterval: time.Second,
		TLSServerCertFile:         "cert",
		TLSServerKeyFile:          "key",
		TLSClientCAFile:           "ca",
	}
}

func validWorkerConfig() Config {
	return Config{
		CoordinatorAddress:   "coordinator:8443",
		TLSClientCertFile:    "worker.crt",
		TLSClientKeyFile:     "worker.key",
		TLSCoordinatorCAFile: "ca.crt",
		WorkerConcurrency:    1,
		WorkerPollInterval:   time.Second,
		RenewInterval:        10 * time.Second,
		RPCTimeout:           time.Second,
		LeaseDuration:        30 * time.Second,
		MetricsListenAddress: "127.0.0.1:9091",
	}
}
