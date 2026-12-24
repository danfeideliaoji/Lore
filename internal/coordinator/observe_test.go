package coordinator

import (
	"testing"
	"time"

	"task-platform/internal/domain"
	storage "task-platform/internal/storage/mysql"
)

func TestObservedServiceRecordsOnlyCommittedOperationFacts(t *testing.T) {
	now := time.Date(2026, time.August, 10, 8, 0, 0, 0, time.UTC)
	observer := &recordingTaskObserver{}
	store := &recordingStore{
		submitTask:  domain.Task{ID: "task-1", State: domain.Pending},
		acquireTask: domain.Task{ID: "task-1", State: domain.Running, Attempt: 1, FencingToken: 1, UpdatedAt: now},
	}
	service := NewObservedService(NewService(store, fixedClock{now: now}, fixedIDGenerator{id: "task-1"}, domain.RetryPolicy{BaseBackoff: time.Second, MaxBackoff: time.Second}, zeroJitter{}), observer)
	if _, err := service.Submit(t.Context(), SubmitInput{IdempotencyKey: "secret-key", TaskType: "echo", Payload: []byte("secret-payload"), MaxAttempts: 1}); err != nil {
		t.Fatalf("Submit() error = %v, want nil", err)
	}
	if _, err := service.Acquire(t.Context(), storage.AcquireRequest{TaskTypes: []string{"echo"}, LeaseOwner: "worker-secret", LeaseDuration: time.Second}); err != nil {
		t.Fatalf("Acquire() error = %v, want nil", err)
	}
	if len(observer.events) != 2 || observer.events[0].operation != "submit" || observer.events[0].state != domain.Pending || observer.events[1].operation != "acquire" || observer.events[1].state != domain.Running {
		t.Fatalf("observer events = %#v, want committed submit and acquire facts", observer.events)
	}
}

type taskEvent struct {
	operation string
	state     domain.State
}

type recordingTaskObserver struct{ events []taskEvent }

func (o *recordingTaskObserver) TaskOperation(operation string, task domain.Task) {
	o.events = append(o.events, taskEvent{operation: operation, state: task.State})
}

func (*recordingTaskObserver) LeaseRejected() {}
