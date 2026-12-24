package observability

import (
	"context"
	"fmt"
	"time"

	"task-platform/internal/domain"
)

// StateCountSource reads current authoritative task-state counts.
type StateCountSource interface {
	StateCounts(context.Context) (map[domain.State]uint64, error)
}

// StateCollector periodically publishes MySQL task-state gauges.
type StateCollector struct {
	source   StateCountSource
	registry *Registry
	interval time.Duration
	report   func(error)
}

func NewStateCollector(source StateCountSource, registry *Registry, interval time.Duration, report func(error)) (*StateCollector, error) {
	if source == nil || registry == nil || interval <= 0 {
		return nil, fmt.Errorf("state count source, registry, and interval are required")
	}
	return &StateCollector{source: source, registry: registry, interval: interval, report: report}, nil
}

func (c *StateCollector) Run(ctx context.Context) error {
	c.collect(ctx)
	ticker := time.NewTicker(c.interval)
	defer ticker.Stop()
	for {
		select {
		case <-ctx.Done():
			return nil
		case <-ticker.C:
			c.collect(ctx)
		}
	}
}

func (c *StateCollector) collect(ctx context.Context) {
	counts, err := c.source.StateCounts(ctx)
	if err != nil {
		if ctx.Err() == nil && c.report != nil {
			c.report(err)
		}
		return
	}
	c.registry.SetTaskStateCounts(counts)
}
