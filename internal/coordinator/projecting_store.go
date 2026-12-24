package coordinator

import (
	"context"
	"time"

	"task-platform/internal/domain"
	"task-platform/internal/schedule"
	storage "task-platform/internal/storage/mysql"
)

// ProjectingStore publishes committed task facts to a non-authoritative index.
// It intentionally performs no MySQL/Redis distributed transaction: committed
// task facts are recoverable from MySQL, while a failed projection is repaired
// later by Recovery.
type ProjectingStore struct {
	store      Store
	projection schedule.Projection
	report     func(error)
	beforeSync func(context.Context, domain.Task) error
}

// NewProjectingStore wraps state storage without changing its transaction boundaries.
func NewProjectingStore(store Store, projection schedule.Projection, report func(error)) *ProjectingStore {
	return &ProjectingStore{store: store, projection: projection, report: report}
}

func (s *ProjectingStore) Submit(ctx context.Context, task domain.Task) (storage.SubmitOutcome, error) {
	outcome, err := s.store.Submit(ctx, task)
	if err == nil {
		s.sync(ctx, outcome.Task)
	}
	return outcome, err
}

func (s *ProjectingStore) Get(ctx context.Context, taskID string) (domain.Task, error) {
	return s.store.Get(ctx, taskID)
}

func (s *ProjectingStore) Cancel(ctx context.Context, taskID string, now time.Time) (domain.Task, error) {
	task, err := s.store.Cancel(ctx, taskID, now)
	return task, s.projectCommitted(ctx, task, err)
}

func (s *ProjectingStore) Acquire(ctx context.Context, request storage.AcquireRequest, now time.Time) (domain.Task, error) {
	task, err := s.store.Acquire(ctx, request, now)
	return task, s.projectCommitted(ctx, task, err)
}

func (s *ProjectingStore) Renew(ctx context.Context, lease storage.LeaseRef, duration time.Duration, now time.Time) (domain.Task, error) {
	task, err := s.store.Renew(ctx, lease, duration, now)
	return task, s.projectCommitted(ctx, task, err)
}

func (s *ProjectingStore) Complete(ctx context.Context, lease storage.LeaseRef, result []byte, now time.Time) (domain.Task, error) {
	task, err := s.store.Complete(ctx, lease, result, now)
	return task, s.projectCommitted(ctx, task, err)
}

func (s *ProjectingStore) Fail(ctx context.Context, request storage.FailRequest, now time.Time) (domain.Task, error) {
	task, err := s.store.Fail(ctx, request, now)
	return task, s.projectCommitted(ctx, task, err)
}

// projectCommitted runs only after the underlying MySQL mutation has returned
// successfully. Projection failure is reported by sync and never becomes the
// caller-visible result or rolls back the committed task fact.
func (s *ProjectingStore) projectCommitted(ctx context.Context, task domain.Task, err error) error {
	if err == nil {
		s.sync(ctx, task)
	}
	return err
}

func (s *ProjectingStore) sync(ctx context.Context, task domain.Task) {
	if s.beforeSync != nil {
		if err := s.beforeSync(ctx, task); err != nil {
			if s.report != nil {
				s.report(err)
			}
			return
		}
	}
	if err := s.projection.Sync(ctx, task); err != nil && s.report != nil {
		s.report(err)
	}
}

var _ Store = (*ProjectingStore)(nil)
