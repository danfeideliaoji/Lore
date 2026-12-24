package mysql

import (
	"context"
	"errors"
	"reflect"
	"testing"
	"time"

	"task-platform/internal/domain"
)

func TestTaskRowRoundTripPreservesTaskAndNormalizesTimesToUTC(t *testing.T) {
	t.Parallel()

	now := time.Date(2026, time.August, 9, 15, 4, 5, 6, time.FixedZone("UTC+8", 8*60*60))
	task, err := domain.NewTaskFromSubmission(domain.Submission{
		TaskID:         "01J4T4SKP8M4V5KX7Y2Q3Z9ABC",
		IdempotencyKey: "request-123",
		TaskType:       "email.send",
		Payload:        []byte("hello"),
		MaxAttempts:    3,
	}, now)
	if err != nil {
		t.Fatal(err)
	}

	leaseOwner := "worker-123"
	leaseExpiresAt := now.Add(time.Minute)
	task.State = domain.Running
	task.Attempt = 1
	task.FencingToken = 1
	task.LeaseOwner = &leaseOwner
	task.LeaseExpiresAt = &leaseExpiresAt
	task.NextRunAt = nil
	task.Result = []byte("result")
	task.LastError = []byte("diagnostic")
	task.Version = 4

	got, err := taskRowFromTask(task).toTask()
	if err != nil {
		t.Fatalf("taskRow.toTask() error = %v, want nil", err)
	}

	want := task
	want.LeaseExpiresAt = utcTimePointer(leaseExpiresAt.Truncate(time.Microsecond))
	want.CreatedAt = now.UTC().Truncate(time.Microsecond)
	want.UpdatedAt = now.UTC().Truncate(time.Microsecond)
	if !reflect.DeepEqual(got, want) {
		t.Fatalf("taskRow round trip = %#v, want %#v", got, want)
	}
	if got.LeaseExpiresAt.Location() != time.UTC || got.CreatedAt.Location() != time.UTC || got.UpdatedAt.Location() != time.UTC {
		t.Fatalf("times = lease %s, created %s, updated %s; want UTC", got.LeaseExpiresAt.Location(), got.CreatedAt.Location(), got.UpdatedAt.Location())
	}
}

func TestRepositorySubmitRejectsPayloadAboveConfiguredLimit(t *testing.T) {
	t.Parallel()

	repository, err := NewRepository(nil, Limits{MaxPayloadBytes: 4, MaxResultBytes: 4, MaxErrorBytes: 4})
	if err != nil {
		t.Fatalf("NewRepository() error = %v, want nil", err)
	}
	task, err := domain.NewTaskFromSubmission(domain.Submission{
		TaskID:         "task-123",
		IdempotencyKey: "request-123",
		TaskType:       "email.send",
		Payload:        []byte("hello"),
		MaxAttempts:    1,
	}, time.Date(2026, time.August, 9, 7, 4, 5, 6, time.UTC))
	if err != nil {
		t.Fatal(err)
	}

	if _, err := repository.Submit(context.Background(), task); !errors.Is(err, ErrPayloadTooLarge) {
		t.Fatalf("Submit() error = %v, want errors.Is(..., ErrPayloadTooLarge)", err)
	}
}

func TestAcquireRequestValidation(t *testing.T) {
	t.Parallel()

	for _, request := range []AcquireRequest{
		{TaskTypes: []string{"email.send"}, LeaseOwner: "worker-1"},
		{TaskTypes: []string{"email.send"}, LeaseDuration: time.Minute},
		{LeaseOwner: "worker-1", LeaseDuration: time.Minute},
		{TaskTypes: []string{""}, LeaseOwner: "worker-1", LeaseDuration: time.Minute},
	} {
		if err := request.validate(); !errors.Is(err, ErrInvalidLeaseRequest) {
			t.Fatalf("AcquireRequest.validate() error = %v, want errors.Is(..., ErrInvalidLeaseRequest)", err)
		}
	}
	if err := (AcquireRequest{TaskTypes: []string{"email.send"}, LeaseOwner: "worker-1", LeaseDuration: time.Minute}).validate(); err != nil {
		t.Fatalf("AcquireRequest.validate() error = %v, want nil", err)
	}
}

func utcTimePointer(value time.Time) *time.Time {
	utc := value.UTC()
	return &utc
}
