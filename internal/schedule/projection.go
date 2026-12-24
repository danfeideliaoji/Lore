// Package schedule contains rebuildable, non-authoritative scheduling projections.
package schedule

import (
	"context"
	"fmt"
	"time"

	"task-platform/internal/domain"
)

// Index stores only rebuildable due-task scheduling data.
type Index interface {
	UpsertDue(context.Context, string, time.Time) error
	Remove(context.Context, string) error
}

// Projection maps authoritative MySQL task facts to the rebuildable index.
// An index member is only a scheduling hint; callers must still use MySQL
// conditional writes to decide whether a task can be acquired.
type Projection struct {
	Index Index
}

// Sync updates or removes one index member using only the supplied task fact.
func (p Projection) Sync(ctx context.Context, task domain.Task) error {
	if p.Index == nil {
		return fmt.Errorf("scheduling index is required")
	}
	if (task.State == domain.Pending || task.State == domain.RetryWaiting) && task.NextRunAt != nil {
		return p.Index.UpsertDue(ctx, task.ID, task.NextRunAt.UTC())
	}
	return p.Index.Remove(ctx, task.ID)
}
