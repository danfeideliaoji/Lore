package worker

import (
	"context"
	"fmt"
	"time"

	pb "task-platform/api/taskplatform/v1"
	"task-platform/internal/domain"
	"task-platform/internal/observability"
	storage "task-platform/internal/storage/mysql"
	transport "task-platform/internal/transport/grpc"

	googlegrpc "google.golang.org/grpc"
	"google.golang.org/grpc/codes"
	"google.golang.org/grpc/status"
	"google.golang.org/protobuf/types/known/durationpb"
	"google.golang.org/protobuf/types/known/timestamppb"
)

// Dial creates a Worker Coordinator client using a verified mTLS connection.
func Dial(ctx context.Context, address, certificateFile, keyFile, caFile string, rpcTimeout time.Duration) (Client, error) {
	if rpcTimeout <= 0 {
		return nil, fmt.Errorf("RPC timeout must be positive")
	}
	connection, err := transport.DialClient(ctx, address, certificateFile, keyFile, caFile, "")
	if err != nil {
		return nil, err
	}
	return &grpcClient{connection: connection, service: pb.NewTaskServiceClient(connection), rpcTimeout: rpcTimeout}, nil
}

type grpcClient struct {
	connection *googlegrpc.ClientConn
	service    pb.TaskServiceClient
	rpcTimeout time.Duration
}

func (c *grpcClient) Acquire(ctx context.Context, types []string, duration time.Duration) (domain.Task, error) {
	requestCtx, cancel := c.requestContext(ctx)
	defer cancel()
	response, err := c.service.AcquireTask(requestCtx, &pb.AcquireTaskRequest{TaskTypes: append([]string(nil), types...), LeaseDuration: durationpb.New(duration)})
	if err != nil {
		return domain.Task{}, coordinatorError(err)
	}
	return taskFromMessage(response.GetTask())
}

func (c *grpcClient) Renew(ctx context.Context, lease storage.LeaseRef, duration time.Duration) (domain.Task, error) {
	requestCtx, cancel := c.requestContext(ctx)
	defer cancel()
	response, err := c.service.RenewLease(requestCtx, &pb.RenewLeaseRequest{Lease: leaseMessage(lease), LeaseDuration: durationpb.New(duration)})
	if err != nil {
		return domain.Task{}, coordinatorError(err)
	}
	return taskFromMessage(response.GetTask())
}

func (c *grpcClient) Complete(ctx context.Context, lease storage.LeaseRef, result []byte) (domain.Task, error) {
	ctx = observability.ContextWithOutgoingGRPCTrace(ctx)
	requestCtx, cancel := c.requestContext(ctx)
	defer cancel()
	response, err := c.service.CompleteTask(requestCtx, &pb.CompleteTaskRequest{Lease: leaseMessage(lease), Result: append([]byte(nil), result...)})
	if err != nil {
		return domain.Task{}, coordinatorError(err)
	}
	return taskFromMessage(response.GetTask())
}

func (c *grpcClient) Fail(ctx context.Context, lease storage.LeaseRef, retryable bool, lastError []byte) (domain.Task, error) {
	ctx = observability.ContextWithOutgoingGRPCTrace(ctx)
	requestCtx, cancel := c.requestContext(ctx)
	defer cancel()
	response, err := c.service.FailTask(requestCtx, &pb.FailTaskRequest{Lease: leaseMessage(lease), Retryable: retryable, LastError: append([]byte(nil), lastError...)})
	if err != nil {
		return domain.Task{}, coordinatorError(err)
	}
	return taskFromMessage(response.GetTask())
}

func (c *grpcClient) Close() error { return c.connection.Close() }

func (c *grpcClient) requestContext(ctx context.Context) (context.Context, context.CancelFunc) {
	return context.WithTimeout(ctx, c.rpcTimeout)
}

func leaseMessage(lease storage.LeaseRef) *pb.Lease {
	return &pb.Lease{TaskId: lease.TaskID, Attempt: uint64(lease.Attempt), FencingToken: uint64(lease.FencingToken)}
}

func taskFromMessage(message *pb.Task) (domain.Task, error) {
	if message == nil {
		return domain.Task{}, fmt.Errorf("task response is required")
	}
	task := domain.Task{
		ID:             message.GetTaskId(),
		IdempotencyKey: message.GetIdempotencyKey(),
		Type:           message.GetTaskType(),
		Payload:        append([]byte(nil), message.GetPayload()...),
		State:          domain.State(message.GetState()),
		Attempt:        domain.Attempt(message.GetAttempt()),
		FencingToken:   domain.FencingToken(message.GetFencingToken()),
		MaxAttempts:    domain.Attempt(message.GetMaxAttempts()),
		Result:         append([]byte(nil), message.GetResult()...),
		LastError:      append([]byte(nil), message.GetLastError()...),
		Version:        message.GetVersion(),
		TraceParent:    message.GetTraceParent(),
		TraceState:     message.GetTraceState(),
	}
	if message.GetLeaseOwner() != "" {
		owner := message.GetLeaseOwner()
		task.LeaseOwner = &owner
	}
	var err error
	if task.CreatedAt, err = timestampValue(message.GetCreatedAt()); err != nil {
		return domain.Task{}, err
	}
	if task.UpdatedAt, err = timestampValue(message.GetUpdatedAt()); err != nil {
		return domain.Task{}, err
	}
	if task.LeaseExpiresAt, err = optionalTimestamp(message.GetLeaseExpiresAt()); err != nil {
		return domain.Task{}, err
	}
	if task.NextRunAt, err = optionalTimestamp(message.GetNextRunAt()); err != nil {
		return domain.Task{}, err
	}
	return task, nil
}

func timestampValue(value *timestamppb.Timestamp) (time.Time, error) {
	if value == nil {
		return time.Time{}, nil
	}
	if err := value.CheckValid(); err != nil {
		return time.Time{}, fmt.Errorf("invalid task timestamp: %w", err)
	}
	return value.AsTime().UTC(), nil
}

func optionalTimestamp(value *timestamppb.Timestamp) (*time.Time, error) {
	if value == nil {
		return nil, nil
	}
	timestamp, err := timestampValue(value)
	if err != nil {
		return nil, err
	}
	return &timestamp, nil
}

func coordinatorError(err error) error {
	switch status.Code(err) {
	case codes.NotFound:
		return fmt.Errorf("coordinator: %w", storage.ErrNoTaskAvailable)
	case codes.FailedPrecondition:
		return fmt.Errorf("coordinator: %w", storage.ErrLeaseInvalid)
	case codes.Canceled:
		return context.Canceled
	case codes.DeadlineExceeded:
		return context.DeadlineExceeded
	default:
		return err
	}
}
