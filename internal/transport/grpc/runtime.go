package grpc

import (
	"context"
	"crypto/tls"
	"fmt"

	pb "task-platform/api/taskplatform/v1"

	googlegrpc "google.golang.org/grpc"
	"google.golang.org/grpc/codes"
	"google.golang.org/grpc/credentials"
	"google.golang.org/grpc/health"
	healthpb "google.golang.org/grpc/health/grpc_health_v1"
	"google.golang.org/grpc/status"
)

// ConcurrentUnaryInterceptor bounds active unary RPC handlers without queueing.
func ConcurrentUnaryInterceptor(limit int) (googlegrpc.UnaryServerInterceptor, error) {
	if limit <= 0 {
		return nil, fmt.Errorf("maximum concurrent RPCs must be positive")
	}
	permits := make(chan struct{}, limit)
	return func(ctx context.Context, request any, info *googlegrpc.UnaryServerInfo, handler googlegrpc.UnaryHandler) (any, error) {
		select {
		case permits <- struct{}{}:
			defer func() { <-permits }()
			return handler(ctx, request)
		default:
			return nil, status.Error(codes.ResourceExhausted, "too many concurrent RPCs")
		}
	}, nil
}

// NewServingServer creates the bounded mTLS RPC server used by the coordinator.
func NewServingServer(tlsConfig *tls.Config, useCases TaskUseCases, maxReceiveBytes, maxConcurrentRPCs int) (*googlegrpc.Server, error) {
	if tlsConfig == nil {
		return nil, fmt.Errorf("TLS configuration is required")
	}
	if maxReceiveBytes <= 0 {
		return nil, fmt.Errorf("maximum receive bytes must be positive")
	}
	interceptor, err := ConcurrentUnaryInterceptor(maxConcurrentRPCs)
	if err != nil {
		return nil, err
	}
	server := googlegrpc.NewServer(
		googlegrpc.Creds(credentials.NewTLS(tlsConfig)),
		googlegrpc.MaxRecvMsgSize(maxReceiveBytes),
		googlegrpc.UnaryInterceptor(interceptor),
	)
	pb.RegisterTaskServiceServer(server, NewServer(useCases))
	healthServer := health.NewServer()
	healthServer.SetServingStatus(pb.TaskService_ServiceDesc.ServiceName, healthpb.HealthCheckResponse_SERVING)
	healthpb.RegisterHealthServer(server, healthServer)
	return server, nil
}
