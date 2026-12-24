package coordinator

import (
	"context"
	"sync"
	"testing"
	"time"

	"task-platform/internal/domain"
)

func TestExpiryScannerStopsWithContext(t *testing.T) {
	now := time.Date(2026, time.August, 10, 7, 4, 5, 0, time.FixedZone("UTC+8", 8*60*60))
	store := &recordingExpiryStore{called: make(chan struct{}, 1)}
	scanner, err := NewExpiryScanner(store, fixedClock{now: now}, domain.RetryPolicy{BaseBackoff: time.Second, MaxBackoff: time.Second}, zeroJitter{}, time.Hour, 7)
	if err != nil {
		t.Fatalf("NewExpiryScanner() error = %v, want nil", err)
	}
	ctx, cancel := context.WithCancel(t.Context())
	done := make(chan error, 1)
	go func() { done <- scanner.Run(ctx) }()
	select {
	case <-store.called:
	case <-time.After(time.Second):
		t.Fatal("scanner did not make its initial bounded expiry call")
	}
	if !store.now.Equal(now.UTC()) || store.now.Location() != time.UTC || store.limit != 7 {
		t.Fatalf("expiry call = now %s limit %d, want UTC %s and 7", store.now, store.limit, now.UTC())
	}
	cancel()
	select {
	case err := <-done:
		if err != nil {
			t.Fatalf("Run() error = %v, want nil", err)
		}
	case <-time.After(time.Second):
		t.Fatal("scanner did not exit with its parent context")
	}
	if store.Calls() != 1 {
		t.Fatalf("expiry calls = %d, want exactly one before cancellation", store.Calls())
	}
}

type recordingExpiryStore struct {
	mu     sync.Mutex
	now    time.Time
	limit  int
	called chan struct{}
	calls  int
}

func (s *recordingExpiryStore) ExpireLeases(_ context.Context, now time.Time, _ domain.RetryPolicy, _ domain.Jitter, limit int) (int, error) {
	s.mu.Lock()
	s.now = now
	s.limit = limit
	s.calls++
	s.mu.Unlock()
	s.called <- struct{}{}
	return 0, nil
}

func (s *recordingExpiryStore) Calls() int {
	s.mu.Lock()
	defer s.mu.Unlock()
	return s.calls
}
