package coordinator

import (
	"context"
	"errors"
	"testing"
	"time"

	"task-platform/internal/domain"
	"task-platform/internal/schedule"
)

func TestProjectingStoreNeverRollsBackCommittedTask(t *testing.T) {
	now := time.Date(2026, time.August, 10, 7, 4, 5, 0, time.UTC)
	task, err := domain.NewTaskFromSubmission(domain.Submission{TaskID: "task-123", IdempotencyKey: "request-123", TaskType: "echo", MaxAttempts: 1}, now)
	if err != nil {
		t.Fatal(err)
	}
	store := &recordingStore{}
	projected := NewProjectingStore(store, schedule.Projection{Index: failingIndex{}}, nil)

	outcome, err := projected.Submit(t.Context(), task)
	if err != nil {
		t.Fatalf("Submit() error = %v, want nil despite projection failure", err)
	}
	if !outcome.Created || outcome.Task.ID != "task-123" || store.submitted.ID != "task-123" {
		t.Fatalf("Submit() outcome = %#v, want committed task unchanged", outcome)
	}
}

func TestProjectingStoreProjectCommittedSyncsOnlySuccessfulMutation(t *testing.T) {
	now := time.Date(2026, time.August, 10, 7, 4, 5, 0, time.UTC)
	task, err := domain.NewTaskFromSubmission(domain.Submission{TaskID: "task-123", IdempotencyKey: "request-123", TaskType: "echo", MaxAttempts: 1}, now)
	if err != nil {
		t.Fatal(err)
	}
	index := &countingIndex{}
	projected := NewProjectingStore(&recordingStore{}, schedule.Projection{Index: index}, nil)
	mutationErr := errors.New("conditional update rejected")

	if err := projected.projectCommitted(t.Context(), task, mutationErr); !errors.Is(err, mutationErr) {
		t.Fatalf("projectCommitted() error = %v, want original mutation error", err)
	}
	if index.upserts != 0 || index.removes != 0 {
		t.Fatalf("projection calls after failed mutation = upserts %d removes %d, want none", index.upserts, index.removes)
	}

	if err := projected.projectCommitted(t.Context(), task, nil); err != nil {
		t.Fatalf("projectCommitted() error = %v, want nil", err)
	}
	if index.upserts != 1 || index.removes != 0 {
		t.Fatalf("projection calls after committed mutation = upserts %d removes %d, want 1 upsert", index.upserts, index.removes)
	}
}

func TestProjectingStoreFaultAfterCommitReportsWithoutRollingBack(t *testing.T) {
	now := time.Date(2026, time.August, 10, 7, 4, 5, 0, time.UTC)
	task, err := domain.NewTaskFromSubmission(domain.Submission{TaskID: "task-123", IdempotencyKey: "request-123", TaskType: "echo", MaxAttempts: 1}, now)
	if err != nil {
		t.Fatal(err)
	}
	index := &countingIndex{}
	var reported error
	projected := NewProjectingStore(&recordingStore{}, schedule.Projection{Index: index}, func(err error) { reported = err })
	projected.beforeSync = func(context.Context, domain.Task) error { return errors.New("injected projection outage") }

	outcome, err := projected.Submit(t.Context(), task)
	if err != nil || !outcome.Created || outcome.Task.ID != task.ID {
		t.Fatalf("Submit() = %#v, %v; want committed task and nil error", outcome, err)
	}
	if index.upserts != 0 || index.removes != 0 {
		t.Fatalf("projection calls = upserts %d removes %d, want none after injected fault", index.upserts, index.removes)
	}
	if reported == nil || reported.Error() != "injected projection outage" {
		t.Fatalf("reported error = %v, want injected projection outage", reported)
	}
}

type countingIndex struct {
	upserts int
	removes int
}

func (i *countingIndex) UpsertDue(context.Context, string, time.Time) error {
	i.upserts++
	return nil
}

func (i *countingIndex) Remove(context.Context, string) error {
	i.removes++
	return nil
}

type failingIndex struct{}

func (failingIndex) UpsertDue(context.Context, string, time.Time) error {
	return errors.New("redis unavailable")
}
func (failingIndex) Remove(context.Context, string) error { return errors.New("redis unavailable") }
