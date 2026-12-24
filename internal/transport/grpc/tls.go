package grpc

import (
	"context"
	"crypto/tls"
	"crypto/x509"
	"fmt"
	"os"

	googlegrpc "google.golang.org/grpc"
	"google.golang.org/grpc/credentials"
)

// NewServerTLSConfig requires a client certificate verified by clientCAs.
func NewServerTLSConfig(certificate tls.Certificate, clientCAs *x509.CertPool) *tls.Config {
	return &tls.Config{
		Certificates: []tls.Certificate{certificate},
		ClientAuth:   tls.RequireAndVerifyClientCert,
		ClientCAs:    clientCAs,
		MinVersion:   tls.VersionTLS13,
	}
}

// LoadServerTLSConfig reads the server certificate and client CA pool from files.
func LoadServerTLSConfig(certificateFile, keyFile, clientCAFile string) (*tls.Config, error) {
	certificate, err := tls.LoadX509KeyPair(certificateFile, keyFile)
	if err != nil {
		return nil, fmt.Errorf("load server certificate and key: %w", err)
	}
	clientCAPEM, err := os.ReadFile(clientCAFile)
	if err != nil {
		return nil, fmt.Errorf("read client CA bundle: %w", err)
	}
	clientCAs := x509.NewCertPool()
	if !clientCAs.AppendCertsFromPEM(clientCAPEM) {
		return nil, fmt.Errorf("parse client CA bundle: no certificates found")
	}
	return NewServerTLSConfig(certificate, clientCAs), nil
}

// LoadClientTLSConfig reads a client certificate and trusted server CA bundle.
// An empty serverName leaves hostname selection to the gRPC dial target.
func LoadClientTLSConfig(certificateFile, keyFile, serverCAFile, serverName string) (*tls.Config, error) {
	certificate, err := tls.LoadX509KeyPair(certificateFile, keyFile)
	if err != nil {
		return nil, fmt.Errorf("load client certificate and key: %w", err)
	}
	serverCAPEM, err := os.ReadFile(serverCAFile)
	if err != nil {
		return nil, fmt.Errorf("read server CA bundle: %w", err)
	}
	roots := x509.NewCertPool()
	if !roots.AppendCertsFromPEM(serverCAPEM) {
		return nil, fmt.Errorf("parse server CA bundle: no certificates found")
	}
	return &tls.Config{Certificates: []tls.Certificate{certificate}, RootCAs: roots, ServerName: serverName, MinVersion: tls.VersionTLS13}, nil
}

// DialClient opens a blocking mTLS gRPC connection using the supplied client
// certificate and trusted server CA bundle. Callers retain ownership of the
// connection and choose the RPC interface they need.
func DialClient(ctx context.Context, address, certificateFile, keyFile, serverCAFile, serverName string) (*googlegrpc.ClientConn, error) {
	config, err := LoadClientTLSConfig(certificateFile, keyFile, serverCAFile, serverName)
	if err != nil {
		return nil, err
	}
	connection, err := googlegrpc.DialContext(ctx, address, googlegrpc.WithBlock(), googlegrpc.WithTransportCredentials(credentials.NewTLS(config)))
	if err != nil {
		return nil, fmt.Errorf("dial coordinator: %w", err)
	}
	return connection, nil
}
