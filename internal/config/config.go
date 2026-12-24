package config

import (
	"fmt"
	"log/slog"
	"net"
	"os"
	"strconv"
	"strings"
	"time"
)

const (
	logLevelEnvironment                  = "TASK_PLATFORM_LOG_LEVEL"
	shutdownTimeoutEnvironment           = "TASK_PLATFORM_SHUTDOWN_TIMEOUT"
	maxPayloadBytesEnvironment           = "TASK_PLATFORM_MAX_PAYLOAD_BYTES"
	maxResultBytesEnvironment            = "TASK_PLATFORM_MAX_RESULT_BYTES"
	maxErrorBytesEnvironment             = "TASK_PLATFORM_MAX_ERROR_BYTES"
	mySQLDSNEnvironment                  = "TASK_PLATFORM_MYSQL_DSN"
	fulfillmentMySQLDSNEnvironment       = "TASK_PLATFORM_FULFILLMENT_MYSQL_DSN"
	grpcListenAddressEnvironment         = "TASK_PLATFORM_GRPC_LISTEN_ADDR"
	maxReceiveBytesEnvironment           = "TASK_PLATFORM_MAX_RECEIVE_BYTES"
	maxConcurrentRPCsEnvironment         = "TASK_PLATFORM_MAX_CONCURRENT_RPCS"
	leaseDurationEnvironment             = "TASK_PLATFORM_LEASE_DURATION"
	retryBaseBackoffEnvironment          = "TASK_PLATFORM_RETRY_BASE_BACKOFF"
	retryMaxBackoffEnvironment           = "TASK_PLATFORM_RETRY_MAX_BACKOFF"
	tlsServerCertFileEnvironment         = "TASK_PLATFORM_TLS_SERVER_CERT_FILE"
	tlsServerKeyFileEnvironment          = "TASK_PLATFORM_TLS_SERVER_KEY_FILE"
	tlsClientCAFileEnvironment           = "TASK_PLATFORM_TLS_CLIENT_CA_FILE"
	coordinatorAddressEnvironment        = "TASK_PLATFORM_COORDINATOR_ADDR"
	tlsWorkerCertFileEnvironment         = "TASK_PLATFORM_TLS_WORKER_CERT_FILE"
	tlsWorkerKeyFileEnvironment          = "TASK_PLATFORM_TLS_WORKER_KEY_FILE"
	tlsCoordinatorCAFileEnvironment      = "TASK_PLATFORM_TLS_COORDINATOR_CA_FILE"
	workerConcurrencyEnvironment         = "TASK_PLATFORM_WORKER_CONCURRENCY"
	workerPollIntervalEnvironment        = "TASK_PLATFORM_WORKER_POLL_INTERVAL"
	renewIntervalEnvironment             = "TASK_PLATFORM_RENEW_INTERVAL"
	rpcTimeoutEnvironment                = "TASK_PLATFORM_RPC_TIMEOUT"
	leaseExpiryScanIntervalEnvironment   = "TASK_PLATFORM_LEASE_EXPIRY_SCAN_INTERVAL"
	leaseExpiryScanLimitEnvironment      = "TASK_PLATFORM_LEASE_EXPIRY_SCAN_LIMIT"
	redisAddressEnvironment              = "TASK_PLATFORM_REDIS_ADDR"
	recoveryScanIntervalEnvironment      = "TASK_PLATFORM_RECOVERY_SCAN_INTERVAL"
	recoveryScanLimitEnvironment         = "TASK_PLATFORM_RECOVERY_SCAN_LIMIT"
	redisOperationTimeoutEnvironment     = "TASK_PLATFORM_REDIS_OPERATION_TIMEOUT"
	metricsListenAddressEnvironment      = "TASK_PLATFORM_METRICS_LISTEN_ADDR"
	metricsCollectionIntervalEnvironment = "TASK_PLATFORM_METRICS_COLLECTION_INTERVAL"
	otlpEndpointEnvironment              = "TASK_PLATFORM_OTLP_ENDPOINT"
	defaultDataLimitBytes                = 1 << 20
)

// Config contains the process-level settings used by the M0 service skeleton.
type Config struct {
	LogLevel                  slog.Level
	ShutdownTimeout           time.Duration
	MaxPayloadBytes           int
	MaxResultBytes            int
	MaxErrorBytes             int
	MySQLDSN                  string
	FulfillmentMySQLDSN       string
	GRPCListenAddress         string
	MaxReceiveBytes           int
	MaxConcurrentRPCs         int
	LeaseDuration             time.Duration
	RetryBaseBackoff          time.Duration
	RetryMaxBackoff           time.Duration
	TLSServerCertFile         string
	TLSServerKeyFile          string
	TLSClientCAFile           string
	CoordinatorAddress        string
	TLSClientCertFile         string
	TLSClientKeyFile          string
	TLSCoordinatorCAFile      string
	WorkerConcurrency         int
	WorkerPollInterval        time.Duration
	RenewInterval             time.Duration
	RPCTimeout                time.Duration
	LeaseExpiryScanInterval   time.Duration
	LeaseExpiryScanLimit      int
	RedisAddress              string
	RecoveryScanInterval      time.Duration
	RecoveryScanLimit         int
	RedisOperationTimeout     time.Duration
	MetricsListenAddress      string
	MetricsCollectionInterval time.Duration
	OTLPEndpoint              string
}

// Load reads configuration from the process environment.
func Load() (Config, error) {
	return LoadFromEnv(os.LookupEnv)
}

// LoadFromEnv reads and validates configuration using the supplied environment lookup.
func LoadFromEnv(lookup func(string) (string, bool)) (Config, error) {
	cfg := Config{
		LogLevel:                  slog.LevelInfo,
		ShutdownTimeout:           10 * time.Second,
		MaxPayloadBytes:           defaultDataLimitBytes,
		MaxResultBytes:            defaultDataLimitBytes,
		MaxErrorBytes:             defaultDataLimitBytes,
		GRPCListenAddress:         ":8443",
		MaxReceiveBytes:           defaultDataLimitBytes,
		MaxConcurrentRPCs:         64,
		LeaseDuration:             30 * time.Second,
		RetryBaseBackoff:          time.Second,
		RetryMaxBackoff:           time.Minute,
		WorkerConcurrency:         1,
		WorkerPollInterval:        time.Second,
		RenewInterval:             10 * time.Second,
		RPCTimeout:                3 * time.Second,
		LeaseExpiryScanInterval:   time.Second,
		LeaseExpiryScanLimit:      64,
		RedisAddress:              "redis:6379",
		RecoveryScanInterval:      time.Minute,
		RecoveryScanLimit:         128,
		RedisOperationTimeout:     time.Second,
		MetricsListenAddress:      "127.0.0.1:9090",
		MetricsCollectionInterval: 10 * time.Second,
	}

	if value, ok := lookup(logLevelEnvironment); ok {
		level, err := parseLogLevel(value)
		if err != nil {
			return Config{}, fmt.Errorf("%s: %w", logLevelEnvironment, err)
		}
		cfg.LogLevel = level
	}

	if err := loadPositiveDuration(lookup, shutdownTimeoutEnvironment, &cfg.ShutdownTimeout); err != nil {
		return Config{}, err
	}

	for _, limit := range []struct {
		environment string
		target      *int
	}{
		{environment: maxPayloadBytesEnvironment, target: &cfg.MaxPayloadBytes},
		{environment: maxResultBytesEnvironment, target: &cfg.MaxResultBytes},
		{environment: maxErrorBytesEnvironment, target: &cfg.MaxErrorBytes},
	} {
		if err := loadPositiveInt(lookup, limit.environment, limit.target); err != nil {
			return Config{}, err
		}
	}

	for _, text := range []struct {
		environment string
		target      *string
	}{
		{environment: mySQLDSNEnvironment, target: &cfg.MySQLDSN},
		{environment: fulfillmentMySQLDSNEnvironment, target: &cfg.FulfillmentMySQLDSN},
		{environment: grpcListenAddressEnvironment, target: &cfg.GRPCListenAddress},
	} {
		loadTrimmed(lookup, text.environment, text.target)
	}
	for _, limit := range []struct {
		environment string
		target      *int
	}{
		{environment: maxReceiveBytesEnvironment, target: &cfg.MaxReceiveBytes},
		{environment: maxConcurrentRPCsEnvironment, target: &cfg.MaxConcurrentRPCs},
	} {
		if err := loadPositiveInt(lookup, limit.environment, limit.target); err != nil {
			return Config{}, err
		}
	}
	for _, duration := range []struct {
		environment string
		target      *time.Duration
	}{
		{environment: leaseDurationEnvironment, target: &cfg.LeaseDuration},
		{environment: retryBaseBackoffEnvironment, target: &cfg.RetryBaseBackoff},
		{environment: retryMaxBackoffEnvironment, target: &cfg.RetryMaxBackoff},
	} {
		if err := loadPositiveDuration(lookup, duration.environment, duration.target); err != nil {
			return Config{}, err
		}
	}
	if err := loadPositiveDuration(lookup, leaseExpiryScanIntervalEnvironment, &cfg.LeaseExpiryScanInterval); err != nil {
		return Config{}, err
	}
	if err := loadPositiveInt(lookup, leaseExpiryScanLimitEnvironment, &cfg.LeaseExpiryScanLimit); err != nil {
		return Config{}, err
	}
	loadTrimmed(lookup, redisAddressEnvironment, &cfg.RedisAddress)
	loadTrimmed(lookup, metricsListenAddressEnvironment, &cfg.MetricsListenAddress)
	if err := loadPositiveDuration(lookup, metricsCollectionIntervalEnvironment, &cfg.MetricsCollectionInterval); err != nil {
		return Config{}, err
	}
	loadTrimmed(lookup, otlpEndpointEnvironment, &cfg.OTLPEndpoint)
	for _, duration := range []struct {
		environment string
		target      *time.Duration
	}{
		{environment: recoveryScanIntervalEnvironment, target: &cfg.RecoveryScanInterval},
		{environment: redisOperationTimeoutEnvironment, target: &cfg.RedisOperationTimeout},
	} {
		if err := loadPositiveDuration(lookup, duration.environment, duration.target); err != nil {
			return Config{}, err
		}
	}
	if err := loadPositiveInt(lookup, recoveryScanLimitEnvironment, &cfg.RecoveryScanLimit); err != nil {
		return Config{}, err
	}
	for _, path := range []struct {
		environment string
		target      *string
	}{
		{environment: tlsServerCertFileEnvironment, target: &cfg.TLSServerCertFile},
		{environment: tlsServerKeyFileEnvironment, target: &cfg.TLSServerKeyFile},
		{environment: tlsClientCAFileEnvironment, target: &cfg.TLSClientCAFile},
	} {
		loadTrimmed(lookup, path.environment, path.target)
	}
	loadTrimmed(lookup, coordinatorAddressEnvironment, &cfg.CoordinatorAddress)
	for _, path := range []struct {
		environment string
		target      *string
	}{
		{environment: tlsWorkerCertFileEnvironment, target: &cfg.TLSClientCertFile},
		{environment: tlsWorkerKeyFileEnvironment, target: &cfg.TLSClientKeyFile},
		{environment: tlsCoordinatorCAFileEnvironment, target: &cfg.TLSCoordinatorCAFile},
	} {
		loadTrimmed(lookup, path.environment, path.target)
	}
	if err := loadPositiveInt(lookup, workerConcurrencyEnvironment, &cfg.WorkerConcurrency); err != nil {
		return Config{}, err
	}
	for _, duration := range []struct {
		environment string
		target      *time.Duration
	}{
		{environment: workerPollIntervalEnvironment, target: &cfg.WorkerPollInterval},
		{environment: renewIntervalEnvironment, target: &cfg.RenewInterval},
		{environment: rpcTimeoutEnvironment, target: &cfg.RPCTimeout},
	} {
		if err := loadPositiveDuration(lookup, duration.environment, duration.target); err != nil {
			return Config{}, err
		}
	}

	return cfg, nil
}

// ValidateWorker checks configuration needed before the worker acquires leases.
func (c Config) ValidateWorker() error {
	for _, required := range []struct {
		name  string
		value string
	}{
		{name: coordinatorAddressEnvironment, value: c.CoordinatorAddress},
		{name: tlsWorkerCertFileEnvironment, value: c.TLSClientCertFile},
		{name: tlsWorkerKeyFileEnvironment, value: c.TLSClientKeyFile},
		{name: tlsCoordinatorCAFileEnvironment, value: c.TLSCoordinatorCAFile},
	} {
		if strings.TrimSpace(required.value) == "" {
			return fmt.Errorf("%s: must be set", required.name)
		}
	}
	if c.WorkerConcurrency <= 0 || c.WorkerPollInterval <= 0 || c.RenewInterval <= 0 || c.RPCTimeout <= 0 || c.LeaseDuration <= 0 {
		return fmt.Errorf("invalid worker runtime limits")
	}
	if c.RenewInterval > c.LeaseDuration/3 {
		return fmt.Errorf("%s: must not exceed one-third of %s", renewIntervalEnvironment, leaseDurationEnvironment)
	}
	if c.RPCTimeout >= c.RenewInterval {
		return fmt.Errorf("%s: must be shorter than %s", rpcTimeoutEnvironment, renewIntervalEnvironment)
	}
	if !validAddress(c.MetricsListenAddress) {
		return fmt.Errorf("%s: must be a valid host:port", metricsListenAddressEnvironment)
	}
	return nil
}

// ValidateCoordinator checks configuration needed before the coordinator accepts RPCs.
func (c Config) ValidateCoordinator() error {
	for _, required := range []struct {
		name  string
		value string
	}{
		{name: mySQLDSNEnvironment, value: c.MySQLDSN},
		{name: grpcListenAddressEnvironment, value: c.GRPCListenAddress},
		{name: tlsServerCertFileEnvironment, value: c.TLSServerCertFile},
		{name: tlsServerKeyFileEnvironment, value: c.TLSServerKeyFile},
		{name: tlsClientCAFileEnvironment, value: c.TLSClientCAFile},
	} {
		if strings.TrimSpace(required.value) == "" {
			return fmt.Errorf("%s: must be set", required.name)
		}
	}
	if c.MaxReceiveBytes <= 0 || c.MaxConcurrentRPCs <= 0 || c.LeaseDuration <= 0 || c.RetryBaseBackoff <= 0 || c.RetryMaxBackoff < c.RetryBaseBackoff || c.LeaseExpiryScanInterval <= 0 || c.LeaseExpiryScanLimit <= 0 || c.RecoveryScanInterval <= 0 || c.RecoveryScanLimit <= 0 || c.RedisOperationTimeout <= 0 || c.MetricsCollectionInterval <= 0 {
		return fmt.Errorf("invalid coordinator runtime limits")
	}
	if !validAddress(c.RedisAddress) {
		return fmt.Errorf("%s: must be a valid host:port", redisAddressEnvironment)
	}
	if !validAddress(c.MetricsListenAddress) {
		return fmt.Errorf("%s: must be a valid host:port", metricsListenAddressEnvironment)
	}
	return nil
}

func validAddress(value string) bool {
	_, port, err := net.SplitHostPort(strings.TrimSpace(value))
	if err != nil || port == "" {
		return false
	}
	parsed, err := strconv.Atoi(port)
	return err == nil && parsed >= 0 && parsed <= 65535
}

func loadPositiveInt(lookup func(string) (string, bool), environment string, target *int) error {
	value, ok := lookup(environment)
	if !ok {
		return nil
	}
	parsed, err := strconv.Atoi(value)
	if err != nil {
		return fmt.Errorf("%s: parse positive integer: %w", environment, err)
	}
	if parsed <= 0 {
		return fmt.Errorf("%s: must be positive", environment)
	}
	*target = parsed
	return nil
}

func loadPositiveDuration(lookup func(string) (string, bool), environment string, target *time.Duration) error {
	value, ok := lookup(environment)
	if !ok {
		return nil
	}
	parsed, err := time.ParseDuration(value)
	if err != nil || parsed <= 0 {
		return fmt.Errorf("%s: must be a positive duration", environment)
	}
	*target = parsed
	return nil
}

func loadTrimmed(lookup func(string) (string, bool), environment string, target *string) {
	if value, ok := lookup(environment); ok {
		*target = strings.TrimSpace(value)
	}
}

func parseLogLevel(value string) (slog.Level, error) {
	switch strings.ToLower(strings.TrimSpace(value)) {
	case "debug":
		return slog.LevelDebug, nil
	case "info":
		return slog.LevelInfo, nil
	case "warn":
		return slog.LevelWarn, nil
	case "error":
		return slog.LevelError, nil
	default:
		return 0, fmt.Errorf("unsupported level %q (want debug, info, warn, or error)", value)
	}
}
