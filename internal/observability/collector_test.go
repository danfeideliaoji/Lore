package observability

import (
	"context"
	"testing"
	"time"

	"task-platform/internal/domain"
)

func TestStateCollectorPublishesAuthoritativeCountsPeriodically(t *testing.T) {
	source := &countSource{counts: map[domain.State]uint64{domain.Pending: 2, domain.Running: 1}, called: make(chan struct{}, 1)}
	registry := NewRegistry()
	collector, err := NewStateCollector(source, registry, time.Millisecond, nil)
	if err != nil {
		t.Fatalf("NewStateCollector() error = %v, want nil", err)
	}
	ctx, cancel := context.WithCancel(t.Context())
	done := make(chan error, 1)
	go func() { done <- collector.Run(ctx) }()
	select {
	case <-source.called:
	case <-time.After(time.Second):
		t.Fatal("collector did not read state counts")
	}
	cancel()
	if err := <-done; err != nil {
		t.Fatalf("Run() error = %v, want nil", err)
	}
	if source.calls < 1 || registry.stateCount(domain.Pending) != 2 || registry.stateCount(domain.Running) != 1 {
		t.Fatalf("collector calls %d counts pending=%d running=%d, want at least one call and 2/1", source.calls, registry.stateCount(domain.Pending), registry.stateCount(domain.Running))
	}
}

type countSource struct {
	counts map[domain.State]uint64
	calls  int
	called chan struct{}
}

func (s *countSource) StateCounts(context.Context) (map[domain.State]uint64, error) {
	s.calls++
	select {
	case s.called <- struct{}{}:
	default:
	}
	return s.counts, nil
}
