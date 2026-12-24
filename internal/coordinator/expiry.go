package coordinator

import (
	"context"
	"fmt"
	"time"

	"task-platform/internal/domain"
)

// ExpiryStore performs one bounded lease-expiry recovery transaction.
type ExpiryStore interface {
	ExpireLeases(context.Context, time.Time, domain.RetryPolicy, domain.Jitter, int) (int, error)
}

// ExpiryScanner invokes bounded MySQL lease recovery until its context ends.
type ExpiryScanner struct {
	store    ExpiryStore
	clock    Clock
	policy   domain.RetryPolicy
	jitter   domain.Jitter
	interval time.Duration
	limit    int
}

// NewExpiryScanner creates a scanner with explicit bounds and dependencies.
func NewExpiryScanner(store ExpiryStore, clock Clock, policy domain.RetryPolicy, jitter domain.Jitter, interval time.Duration, limit int) (*ExpiryScanner, error) {
	if store == nil || clock == nil || jitter == nil || interval <= 0 || limit <= 0 {
		return nil, fmt.Errorf("invalid expiry scanner dependencies or limits")
	}
	if _, err := policy.DelayAfterFailure(1, jitter); err != nil {
		return nil, fmt.Errorf("validate expiry retry policy: %w", err)
	}
	return &ExpiryScanner{store: store, clock: clock, policy: policy, jitter: jitter, interval: interval, limit: limit}, nil
}

// Run performs an initial scan and then scans periodically until cancellation.
func (s *ExpiryScanner) Run(ctx context.Context) error {
	s.scan(ctx)
	ticker := time.NewTicker(s.interval)
	defer ticker.Stop()
	for {
		select {
		case <-ctx.Done():
			return nil
		case <-ticker.C:
			s.scan(ctx)
		}
	}
}

func (s *ExpiryScanner) scan(ctx context.Context) {
	if ctx.Err() != nil {
		return
	}
	_, _ = s.store.ExpireLeases(ctx, s.clock.Now().UTC(), s.policy, s.jitter, s.limit)
}
