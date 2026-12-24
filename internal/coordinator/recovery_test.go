package coordinator

import (
	"context"
	"testing"
	"time"

	"task-platform/internal/domain"
	"task-platform/internal/schedule"
)

func TestRecoveryRebuildsProjectionInBoundedPages(t *testing.T) {
	now := time.Date(2026, time.August, 10, 7, 4, 5, 0, time.UTC)
	source := &pageSource{pages: [][]domain.Task{
		{{ID: "task-1", State: domain.Pending, NextRunAt: timePointer(now)}, {ID: "task-2", State: domain.RetryWaiting, NextRunAt: timePointer(now.Add(time.Second))}},
		{{ID: "task-3", State: domain.Pending, NextRunAt: timePointer(now.Add(2 * time.Second))}},
	}}
	index := &recoveryIndex{}
	recovery, err := NewRecovery(source, schedule.Projection{Index: index}, 2)
	if err != nil {
		t.Fatalf("NewRecovery() error = %v, want nil", err)
	}
	if err := recovery.RunOnce(t.Context()); err != nil {
		t.Fatalf("RunOnce() error = %v, want nil", err)
	}
	if source.limit != 2 || source.calls != 3 {
		t.Fatalf("source limit %d calls %d, want 2 and 3 (including empty page)", source.limit, source.calls)
	}
	if len(index.upserts) != 3 || index.upserts[0] != "task-1" || index.upserts[2] != "task-3" {
		t.Fatalf("recovered tasks = %#v, want all pages", index.upserts)
	}
}

func TestRecoveryRejectsNonAdvancingCursor(t *testing.T) {
	now := time.Date(2026, time.August, 10, 7, 4, 5, 0, time.UTC)
	task := domain.Task{ID: "task-1", State: domain.Pending, NextRunAt: timePointer(now)}
	source := &nonAdvancingSource{task: task}
	recovery, err := NewRecovery(source, schedule.Projection{Index: &recoveryIndex{}}, 1)
	if err != nil {
		t.Fatalf("NewRecovery() error = %v, want nil", err)
	}
	if err := recovery.RunOnce(t.Context()); err == nil {
		t.Fatal("RunOnce() error = nil, want non-advancing cursor error")
	}
}

func TestRecoveryScannerRunsInitiallyAndPeriodically(t *testing.T) {
	runner := &recordingRecovery{runs: make(chan struct{}, 2)}
	scanner, err := NewRecoveryScanner(runner, time.Millisecond, nil)
	if err != nil {
		t.Fatalf("NewRecoveryScanner() error = %v, want nil", err)
	}
	ctx, cancel := context.WithCancel(t.Context())
	defer cancel()
	done := make(chan error, 1)
	go func() { done <- scanner.Run(ctx) }()
	for range 2 {
		select {
		case <-runner.runs:
		case <-time.After(time.Second):
			t.Fatal("recovery scanner did not run")
		}
	}
	cancel()
	select {
	case err := <-done:
		if err != nil {
			t.Fatalf("Run() error = %v, want nil", err)
		}
	case <-time.After(time.Second):
		t.Fatal("recovery scanner did not stop")
	}
}

func timePointer(value time.Time) *time.Time { return &value }

type pageSource struct {
	pages [][]domain.Task
	calls int
	limit int
}

func (s *pageSource) RecoverablePage(_ context.Context, _ *RecoveryCursor, limit int) ([]domain.Task, *RecoveryCursor, error) {
	s.limit = limit
	s.calls++
	index := s.calls - 1
	if index >= len(s.pages) {
		return nil, nil, nil
	}
	page := s.pages[index]
	last := page[len(page)-1]
	return page, &RecoveryCursor{NextRunAt: *last.NextRunAt, TaskID: last.ID}, nil
}

type recoveryIndex struct{ upserts []string }

func (i *recoveryIndex) UpsertDue(_ context.Context, taskID string, _ time.Time) error {
	i.upserts = append(i.upserts, taskID)
	return nil
}

func (i *recoveryIndex) Remove(context.Context, string) error { return nil }

type nonAdvancingSource struct {
	task  domain.Task
	calls int
}

type recordingRecovery struct{ runs chan struct{} }

func (r *recordingRecovery) RunOnce(context.Context) error {
	r.runs <- struct{}{}
	return nil
}

func (s *nonAdvancingSource) RecoverablePage(_ context.Context, cursor *RecoveryCursor, _ int) ([]domain.Task, *RecoveryCursor, error) {
	s.calls++
	if s.calls > 2 {
		return nil, nil, nil
	}
	if cursor == nil {
		return []domain.Task{s.task}, &RecoveryCursor{NextRunAt: *s.task.NextRunAt, TaskID: s.task.ID}, nil
	}
	return []domain.Task{s.task}, cursor, nil
}
