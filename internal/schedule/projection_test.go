package schedule

import (
	"context"
	"testing"
	"time"

	"task-platform/internal/domain"
)

func TestProjectionSyncUsesOnlyRecoverableTaskFacts(t *testing.T) {
	now := time.Date(2026, time.August, 10, 7, 4, 5, 0, time.FixedZone("UTC+8", 8*60*60))
	index := &recordingIndex{}
	projection := Projection{Index: index}
	for _, task := range []domain.Task{
		{ID: "pending", State: domain.Pending, NextRunAt: pointer(now)},
		{ID: "retry", State: domain.RetryWaiting, NextRunAt: pointer(now.Add(time.Minute))},
		{ID: "running", State: domain.Running},
		{ID: "succeeded", State: domain.Succeeded},
	} {
		if err := projection.Sync(t.Context(), task); err != nil {
			t.Fatalf("Sync(%s) error = %v, want nil", task.ID, err)
		}
	}
	if len(index.upserts) != 2 || index.upserts[0].id != "pending" || !index.upserts[0].at.Equal(now.UTC()) || index.upserts[1].id != "retry" {
		t.Fatalf("upserts = %#v, want pending and retry facts", index.upserts)
	}
	if len(index.removals) != 2 || index.removals[0] != "running" || index.removals[1] != "succeeded" {
		t.Fatalf("removals = %#v, want running and terminal facts", index.removals)
	}
}

func pointer(value time.Time) *time.Time { return &value }

type recordingIndex struct {
	upserts  []dueTask
	removals []string
}

type dueTask struct {
	id string
	at time.Time
}

func (i *recordingIndex) UpsertDue(_ context.Context, taskID string, runAt time.Time) error {
	i.upserts = append(i.upserts, dueTask{id: taskID, at: runAt})
	return nil
}

func (i *recordingIndex) Remove(_ context.Context, taskID string) error {
	i.removals = append(i.removals, taskID)
	return nil
}
