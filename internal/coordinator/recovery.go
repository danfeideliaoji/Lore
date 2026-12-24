package coordinator

import (
	"context"
	"fmt"
	"time"

	"task-platform/internal/domain"
	"task-platform/internal/schedule"
	storage "task-platform/internal/storage/mysql"
)

// RecoveryCursor identifies the point after a recoverable task page.
type RecoveryCursor = storage.RecoveryCursor

// RecoverableSource reads authoritative, recoverable task facts in stable pages.
type RecoverableSource interface {
	RecoverablePage(context.Context, *RecoveryCursor, int) ([]domain.Task, *RecoveryCursor, error)
}

// Recovery rebuilds a non-authoritative schedule projection from MySQL facts.
// It is deliberately one-way (MySQL read, projection write), so repeating a
// pass after a crash can duplicate index work but cannot roll back a task fact.
type Recovery struct {
	source     RecoverableSource
	projection schedule.Projection
	limit      int
}

// RecoveryRunner performs one bounded projection-recovery pass.
type RecoveryRunner interface {
	RunOnce(context.Context) error
}

// RecoveryScanner starts recovery once and repeats it without making index
// availability a prerequisite for task-state operations.
type RecoveryScanner struct {
	runner   RecoveryRunner
	interval time.Duration
	report   func(error)
}

func NewRecoveryScanner(runner RecoveryRunner, interval time.Duration, report func(error)) (*RecoveryScanner, error) {
	if runner == nil || interval <= 0 {
		return nil, fmt.Errorf("recovery runner and interval are required")
	}
	return &RecoveryScanner{runner: runner, interval: interval, report: report}, nil
}

func (s *RecoveryScanner) Run(ctx context.Context) error {
	s.run(ctx)
	ticker := time.NewTicker(s.interval)
	defer ticker.Stop()
	for {
		select {
		case <-ctx.Done():
			return nil
		case <-ticker.C:
			s.run(ctx)
		}
	}
}

func (s *RecoveryScanner) run(ctx context.Context) {
	if err := s.runner.RunOnce(ctx); err != nil && ctx.Err() == nil && s.report != nil {
		s.report(err)
	}
}

func NewRecovery(source RecoverableSource, projection schedule.Projection, limit int) (*Recovery, error) {
	if source == nil {
		return nil, fmt.Errorf("recovery source is required")
	}
	if projection.Index == nil {
		return nil, fmt.Errorf("schedule projection index is required")
	}
	if limit <= 0 {
		return nil, fmt.Errorf("recovery page limit must be positive")
	}
	return &Recovery{source: source, projection: projection, limit: limit}, nil
}

// RunOnce repairs the projection in bounded pages. It never writes task state.
func (r *Recovery) RunOnce(ctx context.Context) error {
	var cursor *RecoveryCursor
	for {
		if err := ctx.Err(); err != nil {
			return err
		}
		tasks, next, err := r.source.RecoverablePage(ctx, cursor, r.limit)
		if err != nil {
			return err
		}
		if len(tasks) == 0 {
			return nil
		}
		for _, task := range tasks {
			if err := ctx.Err(); err != nil {
				return err
			}
			if err := r.projection.Sync(ctx, task); err != nil {
				return err
			}
		}
		if next == nil {
			return fmt.Errorf("recoverable page has tasks without a cursor")
		}
		if cursor != nil && !cursorAfter(*next, *cursor) {
			return fmt.Errorf("recoverable page cursor did not advance")
		}
		cursor = next
	}
}

func cursorAfter(next, previous RecoveryCursor) bool {
	if next.NextRunAt.After(previous.NextRunAt) {
		return true
	}
	return next.NextRunAt.Equal(previous.NextRunAt) && next.TaskID > previous.TaskID
}
