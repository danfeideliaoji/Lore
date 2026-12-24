package worker

import (
	"context"
	"errors"
	"sync"
	"testing"
	"time"

	"task-platform/internal/domain"
	storage "task-platform/internal/storage/mysql"
)

func TestHandlerErrorClassification(t *testing.T) {
	tests := []struct {
		name       string
		handlerErr error
		retryable  bool
	}{
		{name: "permanent business error", handlerErr: Permanent(errors.New("invalid recipient")), retryable: false},
		{name: "ordinary error", handlerErr: errors.New("temporary outage"), retryable: true},
	}
	for _, test := range tests {
		t.Run(test.name, func(t *testing.T) {
			client := &failureRecordingClient{task: leasedTask("task-failure", time.Now().UTC()), failed: make(chan struct{})}
			cfg := validWorkerConfig(func(context.Context, domain.Task) ([]byte, error) { return nil, test.handlerErr })
			w, err := New(client, cfg)
			if err != nil {
				t.Fatal(err)
			}
			ctx, cancel := context.WithCancel(t.Context())
			done := make(chan error, 1)
			go func() { done <- w.Run(ctx) }()
			select {
			case <-client.failed:
			case <-time.After(time.Second):
				t.Fatal("Worker did not report handler failure")
			}
			if client.retryable != test.retryable {
				t.Fatalf("retryable = %t, want %t", client.retryable, test.retryable)
			}
			cancel()
			if err := <-done; err != nil {
				t.Fatal(err)
			}
		})
	}
}

func TestWorkerRecordsFixedHandlerOutcomes(t *testing.T) {
	now := time.Now().UTC()
	observer := &recordingObserver{finished: make(chan string, 1)}
	client := &failureRecordingClient{task: leasedTask("task-observed", now), failed: make(chan struct{})}
	cfg := validWorkerConfig(func(context.Context, domain.Task) ([]byte, error) { return nil, Permanent(errors.New("bad input")) })
	cfg.HandlerObserver = observer
	w, err := New(client, cfg)
	if err != nil {
		t.Fatal(err)
	}
	ctx, cancel := context.WithCancel(t.Context())
	done := make(chan error, 1)
	go func() { done <- w.Run(ctx) }()
	select {
	case outcome := <-observer.finished:
		if outcome != "permanent_failure" {
			t.Fatalf("outcome = %q", outcome)
		}
	case <-time.After(time.Second):
		t.Fatal("observer did not receive Handler outcome")
	}
	cancel()
	if err := <-done; err != nil {
		t.Fatal(err)
	}
}

func TestCancelAndWaitCancelsHandlerBeforeReturning(t *testing.T) {
	ctx, cancel := context.WithCancel(t.Context())
	result := make(chan handlerResult, 1)
	handlerExited := make(chan struct{})
	go func() {
		<-ctx.Done()
		close(handlerExited)
		result <- handlerResult{}
	}()

	cancelAndWait(cancel, result)

	select {
	case <-handlerExited:
	default:
		t.Fatal("cancelAndWait returned before the handler exited")
	}
}

func TestNewRejectsUnsafeTimingRelationships(t *testing.T) {
	base := Config{
		Concurrency:   1,
		PollInterval:  time.Second,
		LeaseDuration: 3 * time.Second,
		RenewInterval: time.Second,
		RPCTimeout:    500 * time.Millisecond,
		Handlers:      map[string]Handler{"echo": func(context.Context, domain.Task) ([]byte, error) { return nil, nil }},
	}
	tests := []struct {
		name    string
		mutate  func(*Config)
		wantErr bool
	}{
		{
			name: "renewal interval equal to one third of lease is valid",
		},
		{
			name: "renewal interval just over one third of lease is invalid",
			mutate: func(config *Config) {
				config.RenewInterval = time.Second + time.Millisecond
			},
			wantErr: true,
		},
		{
			name: "renewal interval equal to lease is invalid",
			mutate: func(config *Config) {
				config.RenewInterval = config.LeaseDuration
			},
			wantErr: true,
		},
		{
			name: "RPC timeout equal to renewal interval is invalid",
			mutate: func(config *Config) {
				config.RPCTimeout = config.RenewInterval
			},
			wantErr: true,
		},
		{
			name: "RPC timeout greater than renewal interval is invalid",
			mutate: func(config *Config) {
				config.RPCTimeout = config.RenewInterval + time.Millisecond
			},
			wantErr: true,
		},
	}

	for _, test := range tests {
		t.Run(test.name, func(t *testing.T) {
			config := base
			if test.mutate != nil {
				test.mutate(&config)
			}
			_, err := New(&closingClient{}, config)
			if (err != nil) != test.wantErr {
				t.Fatalf("New() error = %v, want error: %t", err, test.wantErr)
			}
		})
	}
}

func TestWorkerNeverExceedsConfiguredConcurrency(t *testing.T) {
	now := time.Now().UTC()
	client := &poolClient{tasks: []domain.Task{
		leasedTask("task-1", now),
		leasedTask("task-2", now),
		leasedTask("task-3", now),
	}}
	started := make(chan string, 3)
	release := make(chan struct{})
	w, err := New(client, Config{
		Concurrency:   2,
		PollInterval:  time.Second,
		LeaseDuration: time.Minute,
		RenewInterval: 10 * time.Second,
		RPCTimeout:    time.Second,
		Handlers: map[string]Handler{
			"email.send": func(ctx context.Context, task domain.Task) ([]byte, error) {
				started <- task.ID
				<-release
				return []byte("done"), nil
			},
		},
	})
	if err != nil {
		t.Fatalf("New() error = %v, want nil", err)
	}
	ctx, cancel := context.WithCancel(t.Context())
	done := make(chan error, 1)
	go func() { done <- w.Run(ctx) }()
	for range 2 {
		select {
		case <-started:
		case <-time.After(time.Second):
			t.Fatal("expected configured worker slots to start")
		}
	}
	if got := client.AcquireCalls(); got != 2 {
		t.Fatalf("Acquire calls while both slots are busy = %d, want 2", got)
	}
	close(release)
	cancel()
	select {
	case err := <-done:
		if err != nil {
			t.Fatalf("Run() error = %v, want nil", err)
		}
	case <-time.After(time.Second):
		t.Fatal("Worker did not stop after parent cancellation")
	}
}

func TestWorkerReportsActiveTaskCountWhileHandlerRuns(t *testing.T) {
	now := time.Now().UTC()
	client := &poolClient{tasks: []domain.Task{leasedTask("task-1", now)}}
	started := make(chan struct{})
	release := make(chan struct{})
	handlerReturned := make(chan struct{})
	w, err := New(client, Config{
		Concurrency:   1,
		PollInterval:  time.Second,
		LeaseDuration: time.Minute,
		RenewInterval: 10 * time.Second,
		RPCTimeout:    time.Second,
		Handlers: map[string]Handler{
			"email.send": func(context.Context, domain.Task) ([]byte, error) {
				close(started)
				<-release
				close(handlerReturned)
				return []byte("done"), nil
			},
		},
	})
	if err != nil {
		t.Fatalf("New() error = %v, want nil", err)
	}
	ctx, cancel := context.WithCancel(t.Context())
	done := make(chan error, 1)
	go func() { done <- w.Run(ctx) }()
	select {
	case <-started:
	case <-time.After(time.Second):
		t.Fatal("handler did not start")
	}
	if got := w.ActiveTaskCount(); got != 1 {
		t.Fatalf("active task count = %d, want 1", got)
	}
	close(release)
	select {
	case <-handlerReturned:
	case <-time.After(time.Second):
		t.Fatal("handler did not return")
	}
	deadline := time.Now().Add(time.Second)
	for w.ActiveTaskCount() != 0 && time.Now().Before(deadline) {
		time.Sleep(time.Millisecond)
	}
	if got := w.ActiveTaskCount(); got != 0 {
		t.Fatalf("active task count after handler return = %d, want 0", got)
	}
	cancel()
	if err := <-done; err != nil {
		t.Fatalf("Run() error = %v, want nil", err)
	}
}

func TestRenewalRejectionCancelsHandler(t *testing.T) {
	now := time.Now().UTC()
	client := &renewalClient{task: leasedTask("task-1", now), renewed: make(chan struct{})}
	handlerCancelled := make(chan struct{})
	w, err := New(client, Config{
		Concurrency:   1,
		PollInterval:  time.Second,
		LeaseDuration: time.Minute,
		RenewInterval: 10 * time.Millisecond,
		RPCTimeout:    time.Millisecond,
		Handlers: map[string]Handler{
			"email.send": func(ctx context.Context, _ domain.Task) ([]byte, error) {
				<-ctx.Done()
				close(handlerCancelled)
				return nil, ctx.Err()
			},
		},
	})
	if err != nil {
		t.Fatalf("New() error = %v, want nil", err)
	}
	ctx, cancel := context.WithCancel(t.Context())
	done := make(chan error, 1)
	go func() { done <- w.Run(ctx) }()
	select {
	case <-client.renewed:
	case <-time.After(time.Second):
		t.Fatal("Worker did not attempt renewal")
	}
	select {
	case <-handlerCancelled:
	case <-time.After(time.Second):
		t.Fatal("renewal rejection did not cancel handler context")
	}
	if client.CompleteCalls() != 0 {
		t.Fatalf("Complete calls = %d, want 0 after renewal rejection", client.CompleteCalls())
	}
	cancel()
	select {
	case err := <-done:
		if err != nil {
			t.Fatalf("Run() error = %v, want nil", err)
		}
	case <-time.After(time.Second):
		t.Fatal("Worker did not stop")
	}
}

func TestSuccessfulRenewalExtendsConservativeLeaseDeadline(t *testing.T) {
	now := time.Now().UTC()
	task := leasedTask("task-1", now)
	expiresAt := now.Add(40 * time.Millisecond)
	task.LeaseExpiresAt = &expiresAt
	client := &extendingRenewalClient{task: task, renewed: make(chan struct{})}
	handlerCancelled := make(chan struct{})
	w, err := New(client, Config{
		Concurrency:   1,
		PollInterval:  time.Second,
		LeaseDuration: time.Minute,
		RenewInterval: 10 * time.Millisecond,
		RPCTimeout:    time.Millisecond,
		Handlers: map[string]Handler{
			"email.send": func(ctx context.Context, _ domain.Task) ([]byte, error) {
				<-ctx.Done()
				close(handlerCancelled)
				return nil, ctx.Err()
			},
		},
	})
	if err != nil {
		t.Fatalf("New() error = %v, want nil", err)
	}
	ctx, cancel := context.WithCancel(t.Context())
	done := make(chan error, 1)
	go func() { done <- w.Run(ctx) }()
	select {
	case <-client.renewed:
	case <-time.After(time.Second):
		t.Fatal("Worker did not renew the lease")
	}
	select {
	case <-handlerCancelled:
		t.Fatal("handler was cancelled at the original lease deadline after renewal")
	case <-time.After(50 * time.Millisecond):
	}
	cancel()
	select {
	case err := <-done:
		if err != nil {
			t.Fatalf("Run() error = %v, want nil", err)
		}
	case <-time.After(time.Second):
		t.Fatal("Worker did not stop")
	}
}

func TestWorkerShutdownWaitsForSlotsAndClosesClient(t *testing.T) {
	client := &closingClient{acquired: make(chan struct{}, 1)}
	w, err := New(client, Config{
		Concurrency:   1,
		PollInterval:  time.Hour,
		LeaseDuration: time.Minute,
		RenewInterval: 10 * time.Second,
		RPCTimeout:    time.Second,
		Handlers:      map[string]Handler{"echo": func(context.Context, domain.Task) ([]byte, error) { return nil, nil }},
	})
	if err != nil {
		t.Fatalf("New() error = %v, want nil", err)
	}
	ctx, cancel := context.WithCancel(t.Context())
	done := make(chan error, 1)
	go func() { done <- w.Run(ctx) }()
	select {
	case <-client.acquired:
	case <-time.After(time.Second):
		t.Fatal("Worker did not start its slot")
	}
	cancel()
	select {
	case err := <-done:
		if err != nil {
			t.Fatalf("Run() error = %v, want nil", err)
		}
	case <-time.After(time.Second):
		t.Fatal("Worker did not stop after cancellation")
	}
	if client.CloseCalls() != 1 {
		t.Fatalf("Close calls = %d, want 1", client.CloseCalls())
	}
}

func leasedTask(id string, now time.Time) domain.Task {
	owner := "worker-1"
	expiresAt := now.Add(time.Minute)
	return domain.Task{ID: id, Type: "email.send", State: domain.Running, Attempt: 1, FencingToken: 1, LeaseOwner: &owner, UpdatedAt: now, LeaseExpiresAt: &expiresAt}
}

func validWorkerConfig(handler Handler) Config {
	return Config{
		Concurrency:   1,
		PollInterval:  time.Second,
		LeaseDuration: time.Minute,
		RenewInterval: 10 * time.Second,
		RPCTimeout:    time.Second,
		Handlers:      map[string]Handler{"email.send": handler},
	}
}

type poolClient struct {
	mu           sync.Mutex
	tasks        []domain.Task
	acquireCalls int
}

type renewalClient struct {
	mu            sync.Mutex
	task          domain.Task
	acquired      bool
	renewed       chan struct{}
	completeCalls int
}

type closingClient struct {
	mu       sync.Mutex
	acquired chan struct{}
	closed   int
}

type extendingRenewalClient struct {
	mu       sync.Mutex
	task     domain.Task
	acquired bool
	renewed  chan struct{}
	once     sync.Once
}

type failureRecordingClient struct {
	mu        sync.Mutex
	task      domain.Task
	acquired  bool
	failed    chan struct{}
	retryable bool
}

type recordingObserver struct{ finished chan string }

func (o *recordingObserver) HandlerFinished(outcome string, _ time.Duration) { o.finished <- outcome }

func (c *failureRecordingClient) Acquire(context.Context, []string, time.Duration) (domain.Task, error) {
	c.mu.Lock()
	defer c.mu.Unlock()
	if c.acquired {
		return domain.Task{}, storage.ErrNoTaskAvailable
	}
	c.acquired = true
	return c.task, nil
}

func (c *failureRecordingClient) Renew(context.Context, storage.LeaseRef, time.Duration) (domain.Task, error) {
	return domain.Task{}, nil
}
func (c *failureRecordingClient) Complete(context.Context, storage.LeaseRef, []byte) (domain.Task, error) {
	return domain.Task{}, nil
}
func (c *failureRecordingClient) Fail(_ context.Context, _ storage.LeaseRef, retryable bool, _ []byte) (domain.Task, error) {
	c.mu.Lock()
	c.retryable = retryable
	c.mu.Unlock()
	close(c.failed)
	return domain.Task{}, nil
}
func (c *failureRecordingClient) Close() error { return nil }

func (c *extendingRenewalClient) Acquire(context.Context, []string, time.Duration) (domain.Task, error) {
	c.mu.Lock()
	defer c.mu.Unlock()
	if c.acquired {
		return domain.Task{}, storage.ErrNoTaskAvailable
	}
	c.acquired = true
	return c.task, nil
}

func (c *extendingRenewalClient) Renew(context.Context, storage.LeaseRef, time.Duration) (domain.Task, error) {
	c.once.Do(func() { close(c.renewed) })
	now := time.Now().UTC()
	expiresAt := now.Add(200 * time.Millisecond)
	renewed := c.task
	renewed.UpdatedAt = now
	renewed.LeaseExpiresAt = &expiresAt
	return renewed, nil
}

func (c *extendingRenewalClient) Complete(context.Context, storage.LeaseRef, []byte) (domain.Task, error) {
	return domain.Task{}, nil
}

func (c *extendingRenewalClient) Fail(context.Context, storage.LeaseRef, bool, []byte) (domain.Task, error) {
	return domain.Task{}, nil
}

func (c *extendingRenewalClient) Close() error { return nil }

func (c *closingClient) Acquire(context.Context, []string, time.Duration) (domain.Task, error) {
	select {
	case c.acquired <- struct{}{}:
	default:
	}
	return domain.Task{}, storage.ErrNoTaskAvailable
}

func (c *closingClient) Renew(context.Context, storage.LeaseRef, time.Duration) (domain.Task, error) {
	return domain.Task{}, nil
}

func (c *closingClient) Complete(context.Context, storage.LeaseRef, []byte) (domain.Task, error) {
	return domain.Task{}, nil
}

func (c *closingClient) Fail(context.Context, storage.LeaseRef, bool, []byte) (domain.Task, error) {
	return domain.Task{}, nil
}

func (c *closingClient) Close() error {
	c.mu.Lock()
	defer c.mu.Unlock()
	c.closed++
	return nil
}

func (c *closingClient) CloseCalls() int {
	c.mu.Lock()
	defer c.mu.Unlock()
	return c.closed
}

func (c *renewalClient) Acquire(context.Context, []string, time.Duration) (domain.Task, error) {
	c.mu.Lock()
	defer c.mu.Unlock()
	if c.acquired {
		return domain.Task{}, storage.ErrNoTaskAvailable
	}
	c.acquired = true
	return c.task, nil
}

func (c *renewalClient) Renew(context.Context, storage.LeaseRef, time.Duration) (domain.Task, error) {
	close(c.renewed)
	return domain.Task{}, storage.ErrLeaseInvalid
}

func (c *renewalClient) Complete(context.Context, storage.LeaseRef, []byte) (domain.Task, error) {
	c.mu.Lock()
	defer c.mu.Unlock()
	c.completeCalls++
	return domain.Task{}, nil
}

func (c *renewalClient) Fail(context.Context, storage.LeaseRef, bool, []byte) (domain.Task, error) {
	return domain.Task{}, nil
}

func (c *renewalClient) Close() error { return nil }

func (c *renewalClient) CompleteCalls() int {
	c.mu.Lock()
	defer c.mu.Unlock()
	return c.completeCalls
}

func (c *poolClient) Acquire(context.Context, []string, time.Duration) (domain.Task, error) {
	c.mu.Lock()
	defer c.mu.Unlock()
	c.acquireCalls++
	if len(c.tasks) == 0 {
		return domain.Task{}, storage.ErrNoTaskAvailable
	}
	task := c.tasks[0]
	c.tasks = c.tasks[1:]
	return task, nil
}

func (c *poolClient) Renew(context.Context, storage.LeaseRef, time.Duration) (domain.Task, error) {
	return domain.Task{}, nil
}

func (c *poolClient) Complete(context.Context, storage.LeaseRef, []byte) (domain.Task, error) {
	return domain.Task{}, nil
}

func (c *poolClient) Fail(context.Context, storage.LeaseRef, bool, []byte) (domain.Task, error) {
	return domain.Task{}, nil
}

func (c *poolClient) Close() error { return nil }

func (c *poolClient) AcquireCalls() int {
	c.mu.Lock()
	defer c.mu.Unlock()
	return c.acquireCalls
}
