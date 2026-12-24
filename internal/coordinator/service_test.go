package coordinator

import (
	"context"
	"testing"
	"time"

	"task-platform/internal/domain"
	storage "task-platform/internal/storage/mysql"
)

func TestServiceSubmitUsesServerGeneratedID(t *testing.T) {
	now := time.Date(2026, time.August, 9, 7, 4, 5, 0, time.UTC)
	store := &recordingStore{}
	service := NewService(store, fixedClock{now: now}, fixedIDGenerator{id: "task-123"}, domain.RetryPolicy{BaseBackoff: time.Minute, MaxBackoff: time.Minute}, zeroJitter{})

	got, err := service.Submit(t.Context(), SubmitInput{
		IdempotencyKey: "request-123",
		TaskType:       "email.send",
		Payload:        []byte("hello"),
		MaxAttempts:    3,
	})
	if err != nil {
		t.Fatalf("Submit() error = %v, want nil", err)
	}
	if store.submitted.ID != "task-123" || store.submitted.IdempotencyKey != "request-123" || store.submitted.Type != "email.send" {
		t.Fatalf("submitted task = %#v, want server-generated complete task", store.submitted)
	}
	if store.submitted.State != domain.Pending || store.submitted.NextRunAt == nil || !store.submitted.NextRunAt.Equal(now) {
		t.Fatalf("submitted task = %#v, want pending task at %s", store.submitted, now)
	}
	if !got.Created || got.Task.ID != store.submitted.ID {
		t.Fatalf("Submit() outcome = %#v, want created submitted task", got)
	}
}

type fixedClock struct{ now time.Time }

func (c fixedClock) Now() time.Time { return c.now }

type fixedIDGenerator struct{ id string }

func (g fixedIDGenerator) New() (string, error) { return g.id, nil }

type recordingStore struct {
	submitted      domain.Task
	submitTask     domain.Task
	acquireTask    domain.Task
	taskID         string
	acquireRequest storage.AcquireRequest
	lease          storage.LeaseRef
	duration       time.Duration
	result         []byte
	failRequest    storage.FailRequest
	now            time.Time
}

func (s *recordingStore) Submit(_ context.Context, task domain.Task) (storage.SubmitOutcome, error) {
	s.submitted = task
	if s.submitTask.ID != "" {
		return storage.SubmitOutcome{Task: s.submitTask, Created: true}, nil
	}
	return storage.SubmitOutcome{Task: task, Created: true}, nil
}

func (s *recordingStore) Get(_ context.Context, taskID string) (domain.Task, error) {
	s.taskID = taskID
	return domain.Task{ID: taskID}, nil
}

func (s *recordingStore) Cancel(_ context.Context, taskID string, now time.Time) (domain.Task, error) {
	s.taskID, s.now = taskID, now
	return domain.Task{ID: taskID}, nil
}

func (s *recordingStore) Acquire(_ context.Context, request storage.AcquireRequest, now time.Time) (domain.Task, error) {
	s.acquireRequest, s.now = request, now
	if s.acquireTask.ID != "" {
		return s.acquireTask, nil
	}
	return domain.Task{ID: "task-123"}, nil
}

func (s *recordingStore) Renew(_ context.Context, lease storage.LeaseRef, duration time.Duration, now time.Time) (domain.Task, error) {
	s.lease, s.duration, s.now = lease, duration, now
	return domain.Task{ID: lease.TaskID}, nil
}

func (s *recordingStore) Complete(_ context.Context, lease storage.LeaseRef, result []byte, now time.Time) (domain.Task, error) {
	s.lease, s.result, s.now = lease, append([]byte(nil), result...), now
	return domain.Task{ID: lease.TaskID}, nil
}

func (s *recordingStore) Fail(_ context.Context, request storage.FailRequest, now time.Time) (domain.Task, error) {
	s.failRequest, s.now = request, now
	return domain.Task{ID: request.Lease.TaskID}, nil
}

func TestServiceFailComputesRetryTimeOnCoordinator(t *testing.T) {
	now := time.Date(2026, time.August, 9, 7, 4, 5, 0, time.UTC)
	store := &recordingStore{}
	service := NewService(store, fixedClock{now: now}, fixedIDGenerator{id: "unused"}, domain.RetryPolicy{BaseBackoff: time.Minute, MaxBackoff: time.Minute}, zeroJitter{})
	lease := storage.LeaseRef{TaskID: "task-123", Attempt: 1, FencingToken: 1, LeaseOwner: "worker-1"}

	_, err := service.Fail(t.Context(), FailInput{Lease: lease, Retryable: true, LastError: []byte("temporary")})
	if err != nil {
		t.Fatalf("Fail() error = %v, want nil", err)
	}
	if store.failRequest.NextRunAt == nil || !store.failRequest.NextRunAt.Equal(now) {
		t.Fatalf("failure request next run = %v, want %s", store.failRequest.NextRunAt, now)
	}
	if !store.now.Equal(now) {
		t.Fatalf("failure now = %s, want %s", store.now, now)
	}
}

func TestServiceAcquireUsesCoordinatorTime(t *testing.T) {
	now := time.Date(2026, time.August, 9, 7, 4, 5, 0, time.FixedZone("UTC+8", 8*60*60))
	store := &recordingStore{}
	service := NewService(store, fixedClock{now: now}, fixedIDGenerator{id: "unused"}, domain.RetryPolicy{BaseBackoff: time.Minute, MaxBackoff: time.Minute}, zeroJitter{})
	request := storage.AcquireRequest{TaskTypes: []string{"email.send"}, LeaseOwner: "worker-1", LeaseDuration: time.Minute}

	_, err := service.Acquire(t.Context(), request)
	if err != nil {
		t.Fatalf("Acquire() error = %v, want nil", err)
	}
	if !store.now.Equal(now.UTC()) || store.now.Location() != time.UTC {
		t.Fatalf("Acquire() now = %s, want UTC %s", store.now, now.UTC())
	}
	if store.acquireRequest.LeaseOwner != "worker-1" || store.acquireRequest.LeaseDuration != time.Minute {
		t.Fatalf("Acquire() request = %#v, want original request", store.acquireRequest)
	}
}

func TestServiceCompleteUsesCoordinatorTime(t *testing.T) {
	now := time.Date(2026, time.August, 9, 7, 4, 5, 0, time.FixedZone("UTC+8", 8*60*60))
	store := &recordingStore{}
	service := NewService(store, fixedClock{now: now}, fixedIDGenerator{id: "unused"}, domain.RetryPolicy{BaseBackoff: time.Minute, MaxBackoff: time.Minute}, zeroJitter{})
	lease := storage.LeaseRef{TaskID: "task-123", Attempt: 1, FencingToken: 1, LeaseOwner: "worker-1"}

	_, err := service.Complete(t.Context(), CompleteInput{Lease: lease, Result: []byte("done")})
	if err != nil {
		t.Fatalf("Complete() error = %v, want nil", err)
	}
	if !store.now.Equal(now.UTC()) || store.now.Location() != time.UTC {
		t.Fatalf("Complete() now = %s, want UTC %s", store.now, now.UTC())
	}
	if store.lease != lease || string(store.result) != "done" {
		t.Fatalf("Complete() storage input = lease %#v result %q, want %v and %q", store.lease, store.result, lease, "done")
	}
}

func TestServiceGetReadsCurrentTask(t *testing.T) {
	store := &recordingStore{}
	service := NewService(store, fixedClock{}, fixedIDGenerator{id: "unused"}, domain.RetryPolicy{BaseBackoff: time.Minute, MaxBackoff: time.Minute}, zeroJitter{})

	got, err := service.Get(t.Context(), "task-123")
	if err != nil {
		t.Fatalf("Get() error = %v, want nil", err)
	}
	if store.taskID != "task-123" || got.ID != "task-123" {
		t.Fatalf("Get() task = %#v, store ID = %q, want task-123", got, store.taskID)
	}
}

func TestServiceCancelUsesCoordinatorTime(t *testing.T) {
	now := time.Date(2026, time.August, 9, 7, 4, 5, 0, time.FixedZone("UTC+8", 8*60*60))
	store := &recordingStore{}
	service := NewService(store, fixedClock{now: now}, fixedIDGenerator{id: "unused"}, domain.RetryPolicy{BaseBackoff: time.Minute, MaxBackoff: time.Minute}, zeroJitter{})

	got, err := service.Cancel(t.Context(), "task-123")
	if err != nil {
		t.Fatalf("Cancel() error = %v, want nil", err)
	}
	if !store.now.Equal(now.UTC()) || store.now.Location() != time.UTC {
		t.Fatalf("Cancel() now = %s, want UTC %s", store.now, now.UTC())
	}
	if store.taskID != "task-123" || got.ID != "task-123" {
		t.Fatalf("Cancel() task = %#v, store ID = %q, want task-123", got, store.taskID)
	}
}

func TestServiceRenewUsesCoordinatorTime(t *testing.T) {
	now := time.Date(2026, time.August, 9, 7, 4, 5, 0, time.FixedZone("UTC+8", 8*60*60))
	store := &recordingStore{}
	service := NewService(store, fixedClock{now: now}, fixedIDGenerator{id: "unused"}, domain.RetryPolicy{BaseBackoff: time.Minute, MaxBackoff: time.Minute}, zeroJitter{})
	lease := storage.LeaseRef{TaskID: "task-123", Attempt: 2, FencingToken: 3, LeaseOwner: "worker-1"}

	got, err := service.Renew(t.Context(), lease, time.Minute)
	if err != nil {
		t.Fatalf("Renew() error = %v, want nil", err)
	}
	if !store.now.Equal(now.UTC()) || store.now.Location() != time.UTC {
		t.Fatalf("Renew() now = %s, want UTC %s", store.now, now.UTC())
	}
	if store.lease != lease || store.duration != time.Minute || got.ID != "task-123" {
		t.Fatalf("Renew() storage input = lease %#v duration %s task %#v, want %#v, %s, task-123", store.lease, store.duration, got, lease, time.Minute)
	}
}

type zeroJitter struct{}

func (zeroJitter) Duration(time.Duration) time.Duration { return 0 }
