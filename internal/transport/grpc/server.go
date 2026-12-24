// Package grpc adapts coordinator use cases to the generated gRPC contract.
package grpc

import (
	"context"
	"errors"
	"fmt"
	"strings"
	"time"

	pb "task-platform/api/taskplatform/v1"
	"task-platform/internal/coordinator"
	"task-platform/internal/domain"
	"task-platform/internal/observability"
	storage "task-platform/internal/storage/mysql"

	"google.golang.org/grpc/codes"
	"google.golang.org/grpc/credentials"
	"google.golang.org/grpc/peer"
	"google.golang.org/grpc/status"
	"google.golang.org/protobuf/types/known/timestamppb"
)

// TaskUseCases are the coordinator operations exposed by the RPC service.
type TaskUseCases interface {
	Submit(context.Context, coordinator.SubmitInput) (storage.SubmitOutcome, error)
	Get(context.Context, string) (domain.Task, error)
	Cancel(context.Context, string) (domain.Task, error)
	Acquire(context.Context, storage.AcquireRequest) (domain.Task, error)
	Renew(context.Context, storage.LeaseRef, time.Duration) (domain.Task, error)
	Complete(context.Context, coordinator.CompleteInput) (domain.Task, error)
	Fail(context.Context, coordinator.FailInput) (domain.Task, error)
}

// Server implements the generated task service.
type Server struct {
	pb.UnimplementedTaskServiceServer
	useCases TaskUseCases
}

// NewServer constructs a task gRPC service from explicit use cases.
func NewServer(useCases TaskUseCases) *Server {
	return &Server{useCases: useCases}
}

// SubmitTask creates a logical task through the coordinator use case.
func (s *Server) SubmitTask(ctx context.Context, request *pb.SubmitTaskRequest) (*pb.SubmitTaskResponse, error) {
	if request == nil {
		return nil, status.Error(codes.InvalidArgument, "submit request is required")
	}
	ctx = observability.ContextWithIncomingGRPCTrace(ctx)
	ctx, span := observability.Start(ctx, "task.submit")
	defer span.End()
	traceParent, traceState := observability.TraceHeaders(ctx)
	outcome, err := s.useCases.Submit(ctx, coordinator.SubmitInput{
		IdempotencyKey: request.GetIdempotencyKey(),
		TaskType:       request.GetTaskType(),
		Payload:        request.GetPayload(),
		MaxAttempts:    domain.Attempt(request.GetMaxAttempts()),
		TraceParent:    traceParent,
		TraceState:     traceState,
	})
	if err != nil {
		return nil, rpcError(err)
	}
	return &pb.SubmitTaskResponse{Task: taskMessage(outcome.Task), Created: outcome.Created}, nil
}

// GetTask returns the current task fact.
func (s *Server) GetTask(ctx context.Context, request *pb.GetTaskRequest) (*pb.GetTaskResponse, error) {
	if request == nil {
		return nil, status.Error(codes.InvalidArgument, "get request is required")
	}
	task, err := s.useCases.Get(ctx, request.GetTaskId())
	if err != nil {
		return nil, rpcError(err)
	}
	return &pb.GetTaskResponse{Task: taskMessage(task)}, nil
}

// CancelTask transitions a non-terminal task to Cancelled.
func (s *Server) CancelTask(ctx context.Context, request *pb.CancelTaskRequest) (*pb.CancelTaskResponse, error) {
	if request == nil {
		return nil, status.Error(codes.InvalidArgument, "cancel request is required")
	}
	task, err := s.useCases.Cancel(ctx, request.GetTaskId())
	if err != nil {
		return nil, rpcError(err)
	}
	return &pb.CancelTaskResponse{Task: taskMessage(task)}, nil
}

// AcquireTask leases a task for the authenticated worker identity.
func (s *Server) AcquireTask(ctx context.Context, request *pb.AcquireTaskRequest) (*pb.AcquireTaskResponse, error) {
	if request == nil || request.LeaseDuration == nil {
		return nil, status.Error(codes.InvalidArgument, "acquire request and lease duration are required")
	}
	if err := request.LeaseDuration.CheckValid(); err != nil {
		return nil, status.Error(codes.InvalidArgument, fmt.Sprintf("invalid lease duration: %v", err))
	}
	owner, err := leaseOwner(ctx)
	if err != nil {
		return nil, err
	}
	task, err := s.useCases.Acquire(ctx, storage.AcquireRequest{
		TaskTypes:     append([]string(nil), request.GetTaskTypes()...),
		LeaseOwner:    owner,
		LeaseDuration: request.GetLeaseDuration().AsDuration(),
	})
	if err != nil {
		return nil, rpcError(err)
	}
	return &pb.AcquireTaskResponse{Task: taskMessage(task)}, nil
}

// RenewLease extends a current lease owned by the authenticated worker.
func (s *Server) RenewLease(ctx context.Context, request *pb.RenewLeaseRequest) (*pb.RenewLeaseResponse, error) {
	if request == nil || request.Lease == nil || request.LeaseDuration == nil {
		return nil, status.Error(codes.InvalidArgument, "renew request, lease, and lease duration are required")
	}
	if err := request.LeaseDuration.CheckValid(); err != nil || request.LeaseDuration.AsDuration() <= 0 {
		return nil, status.Error(codes.InvalidArgument, "lease duration must be positive and valid")
	}
	owner, err := leaseOwner(ctx)
	if err != nil {
		return nil, err
	}
	task, err := s.useCases.Renew(ctx, leaseReference(request.GetLease(), owner), request.GetLeaseDuration().AsDuration())
	if err != nil {
		return nil, rpcError(err)
	}
	return &pb.RenewLeaseResponse{Task: taskMessage(task)}, nil
}

// CompleteTask records a result for the authenticated worker's current lease.
func (s *Server) CompleteTask(ctx context.Context, request *pb.CompleteTaskRequest) (*pb.CompleteTaskResponse, error) {
	if request == nil || request.Lease == nil {
		return nil, status.Error(codes.InvalidArgument, "complete request and lease are required")
	}
	ctx = observability.ContextWithIncomingGRPCTrace(ctx)
	ctx, span := observability.Start(ctx, "task.complete")
	defer span.End()
	owner, err := leaseOwner(ctx)
	if err != nil {
		return nil, err
	}
	task, err := s.useCases.Complete(ctx, coordinator.CompleteInput{
		Lease:  leaseReference(request.GetLease(), owner),
		Result: request.GetResult(),
	})
	if err != nil {
		return nil, rpcError(err)
	}
	return &pb.CompleteTaskResponse{Task: taskMessage(task)}, nil
}

// FailTask records a failure for the authenticated worker's current lease.
func (s *Server) FailTask(ctx context.Context, request *pb.FailTaskRequest) (*pb.FailTaskResponse, error) {
	if request == nil || request.Lease == nil {
		return nil, status.Error(codes.InvalidArgument, "fail request and lease are required")
	}
	ctx = observability.ContextWithIncomingGRPCTrace(ctx)
	ctx, span := observability.Start(ctx, "task.fail")
	defer span.End()
	owner, err := leaseOwner(ctx)
	if err != nil {
		return nil, err
	}
	task, err := s.useCases.Fail(ctx, coordinator.FailInput{
		Lease:     leaseReference(request.GetLease(), owner),
		Retryable: request.GetRetryable(),
		LastError: request.GetLastError(),
	})
	if err != nil {
		return nil, rpcError(err)
	}
	return &pb.FailTaskResponse{Task: taskMessage(task)}, nil
}

func leaseReference(lease *pb.Lease, owner string) storage.LeaseRef {
	return storage.LeaseRef{
		TaskID:       lease.GetTaskId(),
		Attempt:      domain.Attempt(lease.GetAttempt()),
		FencingToken: domain.FencingToken(lease.GetFencingToken()),
		LeaseOwner:   owner,
	}
}

func leaseOwner(ctx context.Context) (string, error) {
	peerInfo, ok := peer.FromContext(ctx)
	if !ok {
		return "", status.Error(codes.Unauthenticated, "client certificate is required")
	}
	tlsInfo, ok := peerInfo.AuthInfo.(credentials.TLSInfo)
	if !ok || len(tlsInfo.State.PeerCertificates) == 0 {
		return "", status.Error(codes.Unauthenticated, "client certificate is required")
	}
	owner := strings.TrimSpace(tlsInfo.State.PeerCertificates[0].Subject.CommonName)
	if owner == "" {
		return "", status.Error(codes.Unauthenticated, "client certificate common name is required")
	}
	return owner, nil
}

func taskMessage(task domain.Task) *pb.Task {
	message := &pb.Task{
		TaskId:         task.ID,
		IdempotencyKey: task.IdempotencyKey,
		TaskType:       task.Type,
		Payload:        append([]byte(nil), task.Payload...),
		State:          string(task.State),
		Attempt:        uint64(task.Attempt),
		FencingToken:   uint64(task.FencingToken),
		MaxAttempts:    uint64(task.MaxAttempts),
		Result:         append([]byte(nil), task.Result...),
		LastError:      append([]byte(nil), task.LastError...),
		Version:        task.Version,
		CreatedAt:      timestampMessage(task.CreatedAt),
		UpdatedAt:      timestampMessage(task.UpdatedAt),
		TraceParent:    task.TraceParent,
		TraceState:     task.TraceState,
	}
	if task.LeaseOwner != nil {
		message.LeaseOwner = *task.LeaseOwner
	}
	if task.LeaseExpiresAt != nil {
		message.LeaseExpiresAt = timestampMessage(*task.LeaseExpiresAt)
	}
	if task.NextRunAt != nil {
		message.NextRunAt = timestampMessage(*task.NextRunAt)
	}
	return message
}

func timestampMessage(value time.Time) *timestamppb.Timestamp {
	if value.IsZero() {
		return nil
	}
	return timestamppb.New(value.UTC())
}

func rpcError(err error) error {
	switch {
	case errors.Is(err, domain.ErrInvalidSubmission),
		errors.Is(err, domain.ErrInvalidRetryPolicy),
		errors.Is(err, domain.ErrInvalidAttempt),
		errors.Is(err, domain.ErrInvalidJitter),
		errors.Is(err, storage.ErrInvalidLeaseRequest):
		return status.Error(codes.InvalidArgument, err.Error())
	case errors.Is(err, storage.ErrIdempotencyConflict), errors.Is(err, storage.ErrCompletionConflict), errors.Is(err, storage.ErrFailureConflict):
		return status.Error(codes.AlreadyExists, err.Error())
	case errors.Is(err, storage.ErrTaskNotFound), errors.Is(err, storage.ErrNoTaskAvailable):
		return status.Error(codes.NotFound, err.Error())
	case errors.Is(err, storage.ErrLeaseInvalid):
		return status.Error(codes.FailedPrecondition, err.Error())
	case errors.Is(err, storage.ErrPayloadTooLarge), errors.Is(err, storage.ErrResultTooLarge), errors.Is(err, storage.ErrErrorTooLarge):
		return status.Error(codes.ResourceExhausted, err.Error())
	case errors.Is(err, context.Canceled):
		return status.Error(codes.Canceled, err.Error())
	case errors.Is(err, context.DeadlineExceeded):
		return status.Error(codes.DeadlineExceeded, err.Error())
	default:
		return status.Error(codes.Internal, "internal task service error")
	}
}
