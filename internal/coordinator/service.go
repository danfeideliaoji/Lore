// Package coordinator contains task use cases independent of RPC transport.
package coordinator

import (
	"context"
	"fmt"
	"time"

	"task-platform/internal/domain"
	storage "task-platform/internal/storage/mysql"
)

// Clock returns the current coordinator time.
type Clock interface {
	Now() time.Time
}

// IDGenerator creates server-owned task identifiers.
type IDGenerator interface {
	New() (string, error)
}

// Store is the storage operation needed by task submission.
type Store interface {
	Submit(context.Context, domain.Task) (storage.SubmitOutcome, error)
	Get(context.Context, string) (domain.Task, error)
	Cancel(context.Context, string, time.Time) (domain.Task, error)
	Acquire(context.Context, storage.AcquireRequest, time.Time) (domain.Task, error)
	Renew(context.Context, storage.LeaseRef, time.Duration, time.Time) (domain.Task, error)
	Complete(context.Context, storage.LeaseRef, []byte, time.Time) (domain.Task, error)
	Fail(context.Context, storage.FailRequest, time.Time) (domain.Task, error)
}

// Get reads the current task fact from storage.
func (s *Service) Get(ctx context.Context, taskID string) (domain.Task, error) {
	task, err := s.store.Get(ctx, taskID)
	if err != nil {
		return domain.Task{}, fmt.Errorf("get task: %w", err)
	}
	return task, nil
}

// Cancel transitions a non-terminal task to Cancelled using coordinator time.
func (s *Service) Cancel(ctx context.Context, taskID string) (domain.Task, error) {
	task, err := s.store.Cancel(ctx, taskID, s.clock.Now().UTC())
	if err != nil {
		return domain.Task{}, fmt.Errorf("cancel task: %w", err)
	}
	return task, nil
}

// Service coordinates task use cases with injected time and ID generation.
type Service struct {
	store  Store
	clock  Clock
	ids    IDGenerator
	retry  domain.RetryPolicy
	jitter domain.Jitter
}

// SubmitInput contains client-provided immutable task fields.
type SubmitInput struct {
	IdempotencyKey string
	TaskType       string
	Payload        []byte
	MaxAttempts    domain.Attempt
	TraceParent    string
	TraceState     string
}

// FailInput contains the failure report from a worker. Retry timing is chosen
// by the coordinator rather than supplied by the worker.
type FailInput struct {
	Lease     storage.LeaseRef
	Retryable bool
	LastError []byte
}

// CompleteInput contains the result reported by a current worker lease.
type CompleteInput struct {
	Lease  storage.LeaseRef
	Result []byte
}

// NewService constructs task use cases from explicit dependencies.
func NewService(store Store, clock Clock, ids IDGenerator, retry domain.RetryPolicy, jitter domain.Jitter) *Service {
	return &Service{store: store, clock: clock, ids: ids, retry: retry, jitter: jitter}
}

// Fail records a worker failure and schedules any retry from coordinator time.
func (s *Service) Fail(ctx context.Context, input FailInput) (domain.Task, error) {
	now := s.clock.Now().UTC()
	request := storage.FailRequest{
		Lease:     input.Lease,
		Retryable: input.Retryable,
		LastError: append([]byte(nil), input.LastError...),
	}
	if input.Retryable {
		delay, err := s.retry.DelayAfterFailure(input.Lease.Attempt, s.jitter)
		if err != nil {
			return domain.Task{}, fmt.Errorf("compute retry delay: %w", err)
		}
		nextRunAt := now.Add(delay).UTC()
		request.NextRunAt = &nextRunAt
	}
	task, err := s.store.Fail(ctx, request, now)
	if err != nil {
		return domain.Task{}, fmt.Errorf("fail task: %w", err)
	}
	return task, nil
}

// Submit creates a logical task with a server-generated ID.
func (s *Service) Submit(ctx context.Context, input SubmitInput) (storage.SubmitOutcome, error) {
	taskID, err := s.ids.New()
	if err != nil {
		return storage.SubmitOutcome{}, fmt.Errorf("generate task ID: %w", err)
	}
	now := s.clock.Now()
	task, err := domain.NewTaskFromSubmission(domain.Submission{
		TaskID:         taskID,
		IdempotencyKey: input.IdempotencyKey,
		TaskType:       input.TaskType,
		Payload:        input.Payload,
		MaxAttempts:    input.MaxAttempts,
	}, now)
	if err != nil {
		return storage.SubmitOutcome{}, err
	}
	task.TraceParent = input.TraceParent
	task.TraceState = input.TraceState
	outcome, err := s.store.Submit(ctx, task)
	if err != nil {
		return storage.SubmitOutcome{}, fmt.Errorf("submit task: %w", err)
	}
	return outcome, nil
}

// Acquire leases one due task using coordinator time.
func (s *Service) Acquire(ctx context.Context, request storage.AcquireRequest) (domain.Task, error) {
	task, err := s.store.Acquire(ctx, request, s.clock.Now().UTC())
	if err != nil {
		return domain.Task{}, fmt.Errorf("acquire task: %w", err)
	}
	return task, nil
}

// Renew extends a current lease using coordinator time for its validity check.
func (s *Service) Renew(ctx context.Context, lease storage.LeaseRef, duration time.Duration) (domain.Task, error) {
	task, err := s.store.Renew(ctx, lease, duration, s.clock.Now().UTC())
	if err != nil {
		return domain.Task{}, fmt.Errorf("renew lease: %w", err)
	}
	return task, nil
}

// Complete records a result using coordinator time for lease validity.
func (s *Service) Complete(ctx context.Context, input CompleteInput) (domain.Task, error) {
	task, err := s.store.Complete(ctx, input.Lease, append([]byte(nil), input.Result...), s.clock.Now().UTC())
	if err != nil {
		return domain.Task{}, fmt.Errorf("complete task: %w", err)
	}
	return task, nil
}
