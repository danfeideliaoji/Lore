// Package worker runs statically registered task handlers with bounded concurrency.
package worker

import (
	"context"
	"errors"
	"fmt"
	"strings"
	"sync"
	"sync/atomic"
	"time"

	"task-platform/internal/domain"
	"task-platform/internal/observability"
	storage "task-platform/internal/storage/mysql"
)

// Client is the Worker-facing Coordinator RPC boundary.
type Client interface {
	Acquire(context.Context, []string, time.Duration) (domain.Task, error)
	Renew(context.Context, storage.LeaseRef, time.Duration) (domain.Task, error)
	Complete(context.Context, storage.LeaseRef, []byte) (domain.Task, error)
	Fail(context.Context, storage.LeaseRef, bool, []byte) (domain.Task, error)
	Close() error
}

// Handler executes one acquired task and must honor its context.
type Handler func(context.Context, domain.Task) ([]byte, error)

// HandlerObserver receives completed Handler outcomes. Implementations must
// avoid task-controlled labels and must never influence execution.
type HandlerObserver interface {
	HandlerFinished(outcome string, duration time.Duration)
}

type permanentError struct{ cause error }

func (e permanentError) Error() string { return e.cause.Error() }
func (e permanentError) Unwrap() error { return e.cause }

// Permanent marks a non-nil Handler error as a business failure that must not
// be retried. It does not bypass the current lease or fencing checks.
func Permanent(err error) error {
	if err == nil {
		return nil
	}
	return permanentError{cause: err}
}

// Config bounds Worker goroutines and RPC timing.
type Config struct {
	Concurrency     int
	PollInterval    time.Duration
	LeaseDuration   time.Duration
	RenewInterval   time.Duration
	RPCTimeout      time.Duration
	Handlers        map[string]Handler
	HandlerObserver HandlerObserver
}

// Worker owns a bounded set of task slots and its Coordinator client.
type Worker struct {
	client   Client
	config   Config
	handlers map[string]Handler
	types    []string
	active   atomic.Int64
	observer HandlerObserver
}

// New validates and copies the static handler registry.
func New(client Client, config Config) (*Worker, error) {
	if client == nil {
		return nil, fmt.Errorf("worker client is required")
	}
	if config.Concurrency <= 0 || config.PollInterval <= 0 || config.LeaseDuration <= 0 || config.RenewInterval <= 0 || config.RPCTimeout <= 0 || config.RenewInterval > config.LeaseDuration/3 || config.RPCTimeout >= config.RenewInterval {
		return nil, fmt.Errorf("invalid worker limits")
	}
	if len(config.Handlers) == 0 {
		return nil, fmt.Errorf("at least one task handler is required")
	}
	handlers := make(map[string]Handler, len(config.Handlers))
	types := make([]string, 0, len(config.Handlers))
	for taskType, handler := range config.Handlers {
		if strings.TrimSpace(taskType) == "" || handler == nil {
			return nil, fmt.Errorf("handler type and handler must be non-empty")
		}
		handlers[taskType] = handler
		types = append(types, taskType)
	}
	return &Worker{client: client, config: config, handlers: handlers, types: types, observer: config.HandlerObserver}, nil
}

// Run starts exactly Config.Concurrency slots and waits for all of them to exit.
// A slot runs tasks serially, so task load cannot create unbounded goroutines or
// make the Worker acquire more leases than it can supervise.
func (w *Worker) Run(ctx context.Context) error {
	var slots sync.WaitGroup
	slots.Add(w.config.Concurrency)
	for range w.config.Concurrency {
		go func() {
			defer slots.Done()
			w.runSlot(ctx)
		}()
	}
	slots.Wait()
	return w.client.Close()
}

func (w *Worker) runSlot(ctx context.Context) {
	for ctx.Err() == nil {
		requestCtx, cancel := w.rpcContext(ctx)
		task, err := w.client.Acquire(requestCtx, w.types, w.config.LeaseDuration)
		cancel()
		if err != nil {
			if !w.wait(ctx, w.config.PollInterval) {
				return
			}
			continue
		}
		w.runTask(ctx, task)
	}
}

func (w *Worker) runTask(parent context.Context, task domain.Task) {
	parent = observability.ContextWithTraceHeaders(parent, task.TraceParent, task.TraceState)
	parent, span := observability.Start(parent, "task.handler")
	defer span.End()
	w.active.Add(1)
	defer w.active.Add(-1)
	lease := storage.LeaseRef{TaskID: task.ID, Attempt: task.Attempt, FencingToken: task.FencingToken}
	handler, ok := w.handlers[task.Type]
	if !ok {
		w.reportFailure(parent, lease, false, []byte("unsupported task type"))
		return
	}
	if task.LeaseExpiresAt == nil {
		w.reportFailure(parent, lease, false, []byte("missing lease expiry"))
		return
	}
	remaining, ok := w.conservativeLeaseWindow(task)
	if !ok {
		return
	}
	execution, cancelExecution := context.WithCancel(parent)
	defer cancelExecution()
	deadline := time.NewTimer(remaining)
	defer deadline.Stop()
	result := make(chan handlerResult, 1)
	handlerStarted := time.Now()
	go func() {
		output, err := handler(execution, task)
		result <- handlerResult{output: output, err: err}
	}()
	ticker := time.NewTicker(w.config.RenewInterval)
	defer ticker.Stop()
	for {
		select {
		case handled := <-result:
			if execution.Err() != nil {
				return
			}
			if handled.err != nil {
				retryable := !IsPermanent(handled.err)
				w.recordHandlerOutcome(handlerOutcome(retryable), time.Since(handlerStarted))
				w.reportFailure(parent, lease, retryable, []byte(handled.err.Error()))
				return
			}
			w.recordHandlerOutcome("succeeded", time.Since(handlerStarted))
			requestCtx, cancel := w.rpcContext(parent)
			_, _ = w.client.Complete(requestCtx, lease, handled.output)
			cancel()
			return
		case <-ticker.C:
			requestCtx, cancel := w.rpcContext(parent)
			renewed, err := w.client.Renew(requestCtx, lease, w.config.LeaseDuration)
			cancel()
			if err != nil {
				cancelAndWait(cancelExecution, result)
				return
			}
			remaining, ok := w.conservativeLeaseWindow(renewed)
			if !ok {
				cancelAndWait(cancelExecution, result)
				return
			}
			resetTimer(deadline, remaining)
		case <-deadline.C:
			cancelAndWait(cancelExecution, result)
			return
		case <-parent.Done():
			cancelAndWait(cancelExecution, result)
			return
		}
	}
}

func handlerOutcome(retryable bool) string {
	if retryable {
		return "retryable_failure"
	}
	return "permanent_failure"
}

func (w *Worker) recordHandlerOutcome(outcome string, duration time.Duration) {
	if w.observer != nil {
		w.observer.HandlerFinished(outcome, duration)
	}
}

// IsPermanent reports whether err was marked by Permanent. Handler packages
// can use it in contract tests without depending on the private marker type.
func IsPermanent(err error) bool {
	var permanent permanentError
	return errors.As(err, &permanent)
}

// ActiveTaskCount returns the number of task slots processing an acquired task
// across the whole runTask window, including validation, Handler execution, and
// result reporting. It is a monitoring-only snapshot and never controls task
// execution.
func (w *Worker) ActiveTaskCount() int {
	return int(w.active.Load())
}

type handlerResult struct {
	output []byte
	err    error
}

func cancelAndWait(cancel context.CancelFunc, result <-chan handlerResult) {
	cancel()
	// Waiting preserves the slot bound: a Handler that is still returning from a
	// cancelled external call must keep its slot instead of allowing replacement
	// work to accumulate in the background.
	<-result
}

func (w *Worker) reportFailure(parent context.Context, lease storage.LeaseRef, retryable bool, message []byte) {
	requestCtx, cancel := w.rpcContext(parent)
	defer cancel()
	_, _ = w.client.Fail(requestCtx, lease, retryable, message)
}

func (w *Worker) rpcContext(parent context.Context) (context.Context, context.CancelFunc) {
	return context.WithTimeout(parent, w.config.RPCTimeout)
}

func (w *Worker) wait(ctx context.Context, delay time.Duration) bool {
	timer := time.NewTimer(delay)
	defer timer.Stop()
	select {
	case <-ctx.Done():
		return false
	case <-timer.C:
		return true
	}
}

// conservativeLeaseWindow derives a local stop window from Coordinator-returned
// timestamps. The Worker clock only stops work conservatively; it never proves
// that a lease is valid. Callers must cancel and wait when this window expires
// so an already-started Handler cannot outlive the Worker task slot.
func (w *Worker) conservativeLeaseWindow(task domain.Task) (time.Duration, bool) {
	if task.LeaseExpiresAt == nil {
		return 0, false
	}
	remaining := task.LeaseExpiresAt.Sub(task.UpdatedAt) - w.config.RenewInterval
	return remaining, remaining > 0
}

func resetTimer(timer *time.Timer, delay time.Duration) {
	if !timer.Stop() {
		select {
		case <-timer.C:
		default:
		}
	}
	timer.Reset(delay)
}
