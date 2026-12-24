package coordinator

import (
	"context"
	"errors"
	"time"

	"task-platform/internal/domain"
	"task-platform/internal/observability"
	storage "task-platform/internal/storage/mysql"
)

// TaskObserver receives monitoring-only facts after coordinator operations.
// Implementations must not influence task-state decisions.
type TaskObserver interface {
	TaskOperation(string, domain.Task)
	LeaseRejected()
}

// ObservedService forwards use cases and reports only completed outcomes.
type ObservedService struct {
	service  *Service
	observer TaskObserver
}

func NewObservedService(service *Service, observer TaskObserver) *ObservedService {
	return &ObservedService{service: service, observer: observer}
}

func (s *ObservedService) Submit(ctx context.Context, input SubmitInput) (storage.SubmitOutcome, error) {
	outcome, err := s.service.Submit(ctx, input)
	if err == nil {
		s.record("submit", outcome.Task)
	}
	return outcome, err
}

func (s *ObservedService) Get(ctx context.Context, taskID string) (domain.Task, error) {
	return s.service.Get(ctx, taskID)
}

func (s *ObservedService) Cancel(ctx context.Context, taskID string) (domain.Task, error) {
	task, err := s.service.Cancel(ctx, taskID)
	if err == nil {
		s.record("cancel", task)
	}
	return task, err
}

func (s *ObservedService) Acquire(ctx context.Context, request storage.AcquireRequest) (domain.Task, error) {
	task, err := s.service.Acquire(ctx, request)
	if err == nil {
		spanContext := observability.ContextWithTraceHeaders(ctx, task.TraceParent, task.TraceState)
		_, span := observability.Start(spanContext, "task.acquire")
		span.End()
		s.record("acquire", task)
	}
	return task, err
}

func (s *ObservedService) Renew(ctx context.Context, lease storage.LeaseRef, duration time.Duration) (domain.Task, error) {
	task, err := s.service.Renew(ctx, lease, duration)
	if err == nil {
		s.record("renew", task)
	} else {
		s.recordLeaseRejection(err)
	}
	return task, err
}

func (s *ObservedService) Complete(ctx context.Context, input CompleteInput) (domain.Task, error) {
	task, err := s.service.Complete(ctx, input)
	if err == nil {
		s.record("complete", task)
	} else {
		s.recordLeaseRejection(err)
	}
	return task, err
}

func (s *ObservedService) Fail(ctx context.Context, input FailInput) (domain.Task, error) {
	task, err := s.service.Fail(ctx, input)
	if err == nil {
		s.record("fail", task)
	} else {
		s.recordLeaseRejection(err)
	}
	return task, err
}

func (s *ObservedService) record(operation string, task domain.Task) {
	if s.observer != nil {
		s.observer.TaskOperation(operation, task)
	}
}

func (s *ObservedService) recordLeaseRejection(err error) {
	if s.observer != nil && errors.Is(err, storage.ErrLeaseInvalid) {
		s.observer.LeaseRejected()
	}
}
