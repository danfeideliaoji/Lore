package grpc

import (
	"context"
	"crypto/ecdsa"
	"crypto/elliptic"
	"crypto/rand"
	"crypto/tls"
	"crypto/x509"
	"crypto/x509/pkix"
	"encoding/pem"
	"math/big"
	"net"
	"os"
	"path/filepath"
	"testing"
	"time"

	pb "task-platform/api/taskplatform/v1"
	"task-platform/internal/coordinator"
	"task-platform/internal/domain"
	storage "task-platform/internal/storage/mysql"

	googlegrpc "google.golang.org/grpc"
	"google.golang.org/grpc/codes"
	"google.golang.org/grpc/credentials"
	healthpb "google.golang.org/grpc/health/grpc_health_v1"
	"google.golang.org/grpc/status"
	"google.golang.org/protobuf/types/known/durationpb"
)

func TestLoadServerTLSConfigLoadsMutualTLSFiles(t *testing.T) {
	ca := newTestCertificateAuthority(t)
	certificate := ca.leaf(t, "server", []string{"localhost"}, x509.ExtKeyUsageServerAuth)
	certFile, keyFile, caFile := writeTLSFiles(t, certificate, ca)

	config, err := LoadServerTLSConfig(certFile, keyFile, caFile)
	if err != nil {
		t.Fatalf("LoadServerTLSConfig() error = %v, want nil", err)
	}
	if config.MinVersion != tls.VersionTLS13 || config.ClientAuth != tls.RequireAndVerifyClientCert || config.ClientCAs == nil {
		t.Fatalf("TLS config = %#v, want TLS 1.3 with verified client certificates", config)
	}
}

func TestLoadServerTLSConfigRejectsInvalidFiles(t *testing.T) {
	if _, err := LoadServerTLSConfig("missing-cert", "missing-key", "missing-ca"); err == nil {
		t.Fatal("LoadServerTLSConfig() error = nil, want file load error")
	}
}

func TestLoadClientTLSConfigLoadsTLS13WithOptionalServerName(t *testing.T) {
	ca := newTestCertificateAuthority(t)
	certificate := ca.leaf(t, "worker-1", nil, x509.ExtKeyUsageClientAuth)
	certFile, keyFile, caFile := writeTLSFiles(t, certificate, ca)

	config, err := LoadClientTLSConfig(certFile, keyFile, caFile, "coordinator.internal")
	if err != nil {
		t.Fatalf("LoadClientTLSConfig() error = %v, want nil", err)
	}
	if config.MinVersion != tls.VersionTLS13 || config.RootCAs == nil || len(config.Certificates) != 1 || config.ServerName != "coordinator.internal" {
		t.Fatalf("TLS config = %#v, want TLS 1.3 client configuration with explicit server name", config)
	}
}

func TestLoadClientTLSConfigRejectsInvalidFiles(t *testing.T) {
	if _, err := LoadClientTLSConfig("missing-cert", "missing-key", "missing-ca", ""); err == nil {
		t.Fatal("LoadClientTLSConfig() error = nil, want file load error")
	}
}

func TestDialClientUsesVerifiedMutualTLSFiles(t *testing.T) {
	ca := newTestCertificateAuthority(t)
	serverCertificate := ca.leaf(t, "server", []string{"localhost"}, x509.ExtKeyUsageServerAuth)
	clientCertificate := ca.leaf(t, "client-1", nil, x509.ExtKeyUsageClientAuth)
	certificateFile, keyFile, caFile := writeTLSFiles(t, clientCertificate, ca)
	listener, err := net.Listen("tcp", "127.0.0.1:0")
	if err != nil {
		t.Fatal(err)
	}
	defer listener.Close()
	server := googlegrpc.NewServer(googlegrpc.Creds(credentials.NewTLS(NewServerTLSConfig(serverCertificate, ca.pool()))))
	pb.RegisterTaskServiceServer(server, NewServer(&submitterStub{outcome: storage.SubmitOutcome{Task: domain.Task{ID: "task-123"}}}))
	serveErrors := make(chan error, 1)
	go func() { serveErrors <- server.Serve(listener) }()
	defer func() {
		server.Stop()
		<-serveErrors
	}()

	ctx, cancel := context.WithTimeout(t.Context(), 5*time.Second)
	defer cancel()
	connection, err := DialClient(ctx, listener.Addr().String(), certificateFile, keyFile, caFile, "localhost")
	if err != nil {
		t.Fatalf("DialClient() error = %v", err)
	}
	defer connection.Close()
	response, err := pb.NewTaskServiceClient(connection).SubmitTask(ctx, &pb.SubmitTaskRequest{})
	if err != nil || response.GetTask().GetTaskId() != "task-123" {
		t.Fatalf("SubmitTask() = %#v, %v; want task-123, nil", response, err)
	}
}

func TestServerSubmitOverMutualTLS(t *testing.T) {
	ca := newTestCertificateAuthority(t)
	serverCertificate := ca.leaf(t, "server", []string{"localhost"}, x509.ExtKeyUsageServerAuth)
	clientCertificate := ca.leaf(t, "worker-1", nil, x509.ExtKeyUsageClientAuth)
	listener, err := net.Listen("tcp", "127.0.0.1:0")
	if err != nil {
		t.Fatal(err)
	}
	defer listener.Close()

	server := googlegrpc.NewServer(googlegrpc.Creds(credentials.NewTLS(NewServerTLSConfig(serverCertificate, ca.pool()))))
	pb.RegisterTaskServiceServer(server, NewServer(&submitterStub{outcome: storage.SubmitOutcome{Task: domain.Task{ID: "task-123"}}}))
	serveErrors := make(chan error, 1)
	go func() { serveErrors <- server.Serve(listener) }()
	defer func() {
		server.Stop()
		<-serveErrors
	}()

	ctx, cancel := context.WithTimeout(t.Context(), 5*time.Second)
	defer cancel()
	connection, err := googlegrpc.DialContext(ctx, listener.Addr().String(), googlegrpc.WithBlock(), googlegrpc.WithTransportCredentials(credentials.NewTLS(&tls.Config{
		RootCAs:      ca.pool(),
		Certificates: []tls.Certificate{clientCertificate},
		ServerName:   "localhost",
		MinVersion:   tls.VersionTLS13,
	})))
	if err != nil {
		t.Fatalf("DialContext() error = %v, want nil", err)
	}
	defer connection.Close()

	response, err := pb.NewTaskServiceClient(connection).SubmitTask(ctx, &pb.SubmitTaskRequest{})
	if err != nil {
		t.Fatalf("SubmitTask() error = %v, want nil", err)
	}
	if response.GetTask().GetTaskId() != "task-123" {
		t.Fatalf("SubmitTask() response = %#v, want persisted task", response)
	}
}

func TestServerAcquireUsesMutualTLSClientIdentity(t *testing.T) {
	ca := newTestCertificateAuthority(t)
	serverCertificate := ca.leaf(t, "server", []string{"localhost"}, x509.ExtKeyUsageServerAuth)
	clientCertificate := ca.leaf(t, "worker-1", nil, x509.ExtKeyUsageClientAuth)
	listener, err := net.Listen("tcp", "127.0.0.1:0")
	if err != nil {
		t.Fatal(err)
	}
	defer listener.Close()

	useCase := &acquireStub{}
	server, err := NewServingServer(NewServerTLSConfig(serverCertificate, ca.pool()), useCase, 1024, 1)
	if err != nil {
		t.Fatalf("NewServingServer() error = %v, want nil", err)
	}
	serveErrors := make(chan error, 1)
	go func() { serveErrors <- server.Serve(listener) }()
	defer func() {
		server.Stop()
		<-serveErrors
	}()

	ctx, cancel := context.WithTimeout(t.Context(), 5*time.Second)
	defer cancel()
	connection, err := googlegrpc.DialContext(ctx, listener.Addr().String(), googlegrpc.WithBlock(), googlegrpc.WithTransportCredentials(credentials.NewTLS(&tls.Config{
		RootCAs:      ca.pool(),
		Certificates: []tls.Certificate{clientCertificate},
		ServerName:   "localhost",
		MinVersion:   tls.VersionTLS13,
	})))
	if err != nil {
		t.Fatalf("DialContext() error = %v, want nil", err)
	}
	defer connection.Close()

	_, err = pb.NewTaskServiceClient(connection).AcquireTask(ctx, &pb.AcquireTaskRequest{
		TaskTypes:     []string{"email.send"},
		LeaseDuration: durationpb.New(time.Minute),
	})
	if err != nil {
		t.Fatalf("AcquireTask() error = %v, want nil", err)
	}
	if useCase.request.LeaseOwner != "worker-1" {
		t.Fatalf("Acquire() owner = %q, want mTLS common name worker-1", useCase.request.LeaseOwner)
	}
	health, err := healthpb.NewHealthClient(connection).Check(ctx, &healthpb.HealthCheckRequest{Service: pb.TaskService_ServiceDesc.ServiceName})
	if err != nil || health.GetStatus() != healthpb.HealthCheckResponse_SERVING {
		t.Fatalf("Health.Check() response = %#v, error = %v, want serving", health, err)
	}
}

func TestSubmitTimeoutLeavesResultUnknownUntilClientQueries(t *testing.T) {
	ca := newTestCertificateAuthority(t)
	serverCertificate := ca.leaf(t, "server", []string{"localhost"}, x509.ExtKeyUsageServerAuth)
	clientCertificate := ca.leaf(t, "client-1", nil, x509.ExtKeyUsageClientAuth)
	listener, err := net.Listen("tcp", "127.0.0.1:0")
	if err != nil {
		t.Fatal(err)
	}
	defer listener.Close()

	useCase := &timeoutSubmitter{task: domain.Task{ID: "task-123"}, submitted: make(chan struct{})}
	// The reconciliation query may overlap the timed-out handler while its
	// cancellation propagates. Concurrency rejection is tested separately.
	server, err := NewServingServer(NewServerTLSConfig(serverCertificate, ca.pool()), useCase, 1024, 2)
	if err != nil {
		t.Fatalf("NewServingServer() error = %v, want nil", err)
	}
	serveErrors := make(chan error, 1)
	go func() { serveErrors <- server.Serve(listener) }()
	defer func() {
		server.Stop()
		<-serveErrors
	}()

	connectionContext, cancelConnection := context.WithTimeout(t.Context(), 5*time.Second)
	defer cancelConnection()
	connection, err := googlegrpc.DialContext(connectionContext, listener.Addr().String(), googlegrpc.WithBlock(), googlegrpc.WithTransportCredentials(credentials.NewTLS(&tls.Config{
		RootCAs:      ca.pool(),
		Certificates: []tls.Certificate{clientCertificate},
		ServerName:   "localhost",
		MinVersion:   tls.VersionTLS13,
	})))
	if err != nil {
		t.Fatalf("DialContext() error = %v, want nil", err)
	}
	defer connection.Close()

	requestContext, cancelRequest := context.WithTimeout(t.Context(), 100*time.Millisecond)
	defer cancelRequest()
	_, err = pb.NewTaskServiceClient(connection).SubmitTask(requestContext, &pb.SubmitTaskRequest{IdempotencyKey: "request-123", TaskType: "email.send", MaxAttempts: 1})
	if got, want := status.Code(err), codes.DeadlineExceeded; got != want {
		t.Fatalf("SubmitTask() status = %s, want %s (error %v)", got, want, err)
	}
	select {
	case <-useCase.submitted:
	case <-time.After(time.Second):
		t.Fatal("Submit() was not invoked before the deadline")
	}
	got, err := pb.NewTaskServiceClient(connection).GetTask(t.Context(), &pb.GetTaskRequest{TaskId: "task-123"})
	if err != nil {
		t.Fatalf("GetTask() error = %v, want nil", err)
	}
	if got.GetTask().GetTaskId() != "task-123" {
		t.Fatalf("GetTask() response = %#v, want persisted task", got)
	}
}

func TestServerRejectsUntrustedClientCertificate(t *testing.T) {
	trustedCA := newTestCertificateAuthority(t)
	untrustedCA := newTestCertificateAuthority(t)
	serverCertificate := trustedCA.leaf(t, "server", []string{"localhost"}, x509.ExtKeyUsageServerAuth)
	untrustedClient := untrustedCA.leaf(t, "worker-1", nil, x509.ExtKeyUsageClientAuth)
	listener, err := net.Listen("tcp", "127.0.0.1:0")
	if err != nil {
		t.Fatal(err)
	}
	defer listener.Close()
	server, err := NewServingServer(NewServerTLSConfig(serverCertificate, trustedCA.pool()), &submitterStub{}, 1024, 1)
	if err != nil {
		t.Fatalf("NewServingServer() error = %v, want nil", err)
	}
	serveErrors := make(chan error, 1)
	go func() { serveErrors <- server.Serve(listener) }()
	defer func() {
		server.Stop()
		<-serveErrors
	}()

	ctx, cancel := context.WithTimeout(t.Context(), time.Second)
	defer cancel()
	connection, err := googlegrpc.DialContext(ctx, listener.Addr().String(), googlegrpc.WithBlock(), googlegrpc.WithTransportCredentials(credentials.NewTLS(&tls.Config{
		RootCAs:      trustedCA.pool(),
		Certificates: []tls.Certificate{untrustedClient},
		ServerName:   "localhost",
		MinVersion:   tls.VersionTLS13,
	})))
	if err == nil {
		_ = connection.Close()
		t.Fatal("gRPC dial succeeded with an untrusted client certificate")
	}
}

func TestServerRejectsOversizedRPCMessage(t *testing.T) {
	ca := newTestCertificateAuthority(t)
	serverCertificate := ca.leaf(t, "server", []string{"localhost"}, x509.ExtKeyUsageServerAuth)
	clientCertificate := ca.leaf(t, "client-1", nil, x509.ExtKeyUsageClientAuth)
	listener, err := net.Listen("tcp", "127.0.0.1:0")
	if err != nil {
		t.Fatal(err)
	}
	defer listener.Close()
	server, err := NewServingServer(NewServerTLSConfig(serverCertificate, ca.pool()), &submitterStub{}, 1, 1)
	if err != nil {
		t.Fatalf("NewServingServer() error = %v, want nil", err)
	}
	serveErrors := make(chan error, 1)
	go func() { serveErrors <- server.Serve(listener) }()
	defer func() {
		server.Stop()
		<-serveErrors
	}()

	ctx, cancel := context.WithTimeout(t.Context(), 5*time.Second)
	defer cancel()
	connection, err := googlegrpc.DialContext(ctx, listener.Addr().String(), googlegrpc.WithBlock(), googlegrpc.WithTransportCredentials(credentials.NewTLS(&tls.Config{
		RootCAs:      ca.pool(),
		Certificates: []tls.Certificate{clientCertificate},
		ServerName:   "localhost",
		MinVersion:   tls.VersionTLS13,
	})))
	if err != nil {
		t.Fatalf("DialContext() error = %v, want nil", err)
	}
	defer connection.Close()

	_, err = pb.NewTaskServiceClient(connection).SubmitTask(ctx, &pb.SubmitTaskRequest{IdempotencyKey: "request-123", TaskType: "email.send", Payload: make([]byte, 32), MaxAttempts: 1})
	if got, want := status.Code(err), codes.ResourceExhausted; got != want {
		t.Fatalf("SubmitTask() status = %s, want %s (error %v)", got, want, err)
	}
}

type testCertificateAuthority struct {
	certificate *x509.Certificate
	key         *ecdsa.PrivateKey
	trust       *x509.CertPool
}

type timeoutSubmitter struct {
	submitterStub
	task      domain.Task
	submitted chan struct{}
}

func (s *timeoutSubmitter) Submit(ctx context.Context, input coordinator.SubmitInput) (storage.SubmitOutcome, error) {
	s.input = input
	close(s.submitted)
	<-ctx.Done()
	return storage.SubmitOutcome{Task: s.task, Created: true}, ctx.Err()
}

func (s *timeoutSubmitter) Get(_ context.Context, _ string) (domain.Task, error) {
	return s.task, nil
}

func newTestCertificateAuthority(t *testing.T) testCertificateAuthority {
	t.Helper()
	key, err := ecdsa.GenerateKey(elliptic.P256(), rand.Reader)
	if err != nil {
		t.Fatal(err)
	}
	now := time.Now()
	template := &x509.Certificate{
		SerialNumber:          big.NewInt(1),
		Subject:               pkix.Name{CommonName: "test-ca"},
		NotBefore:             now.Add(-time.Minute),
		NotAfter:              now.Add(time.Hour),
		IsCA:                  true,
		BasicConstraintsValid: true,
		KeyUsage:              x509.KeyUsageCertSign | x509.KeyUsageDigitalSignature,
	}
	encoded, err := x509.CreateCertificate(rand.Reader, template, template, &key.PublicKey, key)
	if err != nil {
		t.Fatal(err)
	}
	certificate, err := x509.ParseCertificate(encoded)
	if err != nil {
		t.Fatal(err)
	}
	pool := x509.NewCertPool()
	pool.AddCert(certificate)
	return testCertificateAuthority{certificate: certificate, key: key, trust: pool}
}

func (ca testCertificateAuthority) leaf(t *testing.T, commonName string, dnsNames []string, usage x509.ExtKeyUsage) tls.Certificate {
	t.Helper()
	key, err := ecdsa.GenerateKey(elliptic.P256(), rand.Reader)
	if err != nil {
		t.Fatal(err)
	}
	template := &x509.Certificate{
		SerialNumber: big.NewInt(time.Now().UnixNano()),
		Subject:      pkix.Name{CommonName: commonName},
		DNSNames:     dnsNames,
		NotBefore:    time.Now().Add(-time.Minute),
		NotAfter:     time.Now().Add(time.Hour),
		KeyUsage:     x509.KeyUsageDigitalSignature,
		ExtKeyUsage:  []x509.ExtKeyUsage{usage},
	}
	encoded, err := x509.CreateCertificate(rand.Reader, template, ca.certificate, &key.PublicKey, ca.key)
	if err != nil {
		t.Fatal(err)
	}
	keyEncoded, err := x509.MarshalPKCS8PrivateKey(key)
	if err != nil {
		t.Fatal(err)
	}
	return mustKeyPair(t, pem.EncodeToMemory(&pem.Block{Type: "CERTIFICATE", Bytes: encoded}), pem.EncodeToMemory(&pem.Block{Type: "PRIVATE KEY", Bytes: keyEncoded}))
}

func (ca testCertificateAuthority) pool() *x509.CertPool {
	return ca.trust
}

func mustKeyPair(t *testing.T, certificate, key []byte) tls.Certificate {
	t.Helper()
	pair, err := tls.X509KeyPair(certificate, key)
	if err != nil {
		t.Fatal(err)
	}
	return pair
}

func writeTLSFiles(t *testing.T, certificate tls.Certificate, ca testCertificateAuthority) (string, string, string) {
	t.Helper()
	directory := t.TempDir()
	certFile := filepath.Join(directory, "server.crt")
	keyFile := filepath.Join(directory, "server.key")
	caFile := filepath.Join(directory, "ca.crt")
	key, err := x509.MarshalPKCS8PrivateKey(certificate.PrivateKey)
	if err != nil {
		t.Fatal(err)
	}
	if err := os.WriteFile(certFile, pem.EncodeToMemory(&pem.Block{Type: "CERTIFICATE", Bytes: certificate.Certificate[0]}), 0o600); err != nil {
		t.Fatal(err)
	}
	if err := os.WriteFile(keyFile, pem.EncodeToMemory(&pem.Block{Type: "PRIVATE KEY", Bytes: key}), 0o600); err != nil {
		t.Fatal(err)
	}
	if err := os.WriteFile(caFile, pem.EncodeToMemory(&pem.Block{Type: "CERTIFICATE", Bytes: ca.certificate.Raw}), 0o600); err != nil {
		t.Fatal(err)
	}
	return certFile, keyFile, caFile
}
