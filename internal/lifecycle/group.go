// Package lifecycle owns the bounded lifetime of fixed background tasks.
package lifecycle

import (
	"context"
	"sync"
)

// Task runs until its context is cancelled or it reaches a terminal error.
type Task func(context.Context) error

// Group starts a fixed set of tasks with one shared cancellation context.
// It never accepts work after construction, so its goroutine count is bounded
// by the caller-supplied task count.
type Group struct {
	cancel context.CancelFunc
	done   chan struct{}
	mu     sync.Mutex
	errors []error
	once   sync.Once
}

// Start begins every supplied task immediately.
func Start(parent context.Context, tasks ...Task) *Group {
	ctx, cancel := context.WithCancel(parent)
	group := &Group{cancel: cancel, done: make(chan struct{})}
	var workers sync.WaitGroup
	workers.Add(len(tasks))
	for _, task := range tasks {
		task := task
		go func() {
			defer workers.Done()
			if task == nil {
				return
			}
			if err := task(ctx); err != nil {
				group.mu.Lock()
				group.errors = append(group.errors, err)
				group.mu.Unlock()
			}
		}()
	}
	go func() {
		workers.Wait()
		close(group.done)
	}()
	return group
}

// Stop cancels every task. It is safe to call more than once.
func (g *Group) Stop() {
	if g != nil {
		g.once.Do(g.cancel)
	}
}

// Wait waits for every task and returns only their non-nil errors.
func (g *Group) Wait() []error {
	if g == nil {
		return nil
	}
	<-g.done
	g.mu.Lock()
	defer g.mu.Unlock()
	return append([]error(nil), g.errors...)
}
