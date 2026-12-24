package mysql

import (
	"context"
	"errors"
	"fmt"
	"reflect"
	"sync"
	"testing"
	"time"

	"task-platform/internal/domain"
)

func TestRepositorySubmitCreatesPendingTask(t *testing.T) {
	repository := integrationRepository(t)
	now := time.Date(2026, time.August, 9, 7, 4, 5, 6, time.UTC)
	task, err := domain.NewTaskFromSubmission(domain.Submission{
		TaskID:         "01J4T4SKP8M4V5KX7Y2Q3Z9ABC",
		IdempotencyKey: "request-123",
		TaskType:       "email.send",
		Payload:        []byte("hello"),
		MaxAttempts:    3,
	}, now)
	if err != nil {
		t.Fatal(err)
	}

	got, err := repository.Submit(t.Context(), task)
	if err != nil {
		t.Fatalf("Submit() error = %v, want nil", err)
	}
	if !got.Created {
		t.Fatal("Submit() Created = false, want true")
	}
	want := persistedTask(task)
	if !reflect.DeepEqual(got.Task, want) {
		t.Fatalf("Submit() task = %#v, want %#v", got.Task, want)
	}
}

func TestRepositorySubmitReturnsExistingTaskForSameSubmission(t *testing.T) {
	repository := integrationRepository(t)
	now := time.Date(2026, time.August, 9, 7, 4, 5, 6, time.UTC)
	first := newSubmissionTask(t, "01J4T4SKP8M4V5KX7Y2Q3Z9ABC", "request-123", "email.send", []byte("hello"), 3, now)
	duplicate := newSubmissionTask(t, "01J4T4SKP8M4V5KX7Y2Q3Z9DEF", "request-123", "email.send", []byte("hello"), 3, now.Add(time.Second))

	created, err := repository.Submit(t.Context(), first)
	if err != nil {
		t.Fatalf("first Submit() error = %v, want nil", err)
	}
	got, err := repository.Submit(t.Context(), duplicate)
	if err != nil {
		t.Fatalf("duplicate Submit() error = %v, want nil", err)
	}
	if !created.Created || got.Created {
		t.Fatalf("Created values = first %t, duplicate %t; want true, false", created.Created, got.Created)
	}
	want := persistedTask(first)
	if !reflect.DeepEqual(created.Task, want) || !reflect.DeepEqual(got.Task, want) {
		t.Fatalf("Submit() tasks = first %#v, duplicate %#v; want persisted task %#v", created.Task, got.Task, want)
	}
}

func TestRepositorySubmitRejectsConflictingIdempotencyKey(t *testing.T) {
	tests := []struct {
		name        string
		taskType    string
		payload     []byte
		maxAttempts domain.Attempt
	}{
		{name: "payload", taskType: "email.send", payload: []byte("different"), maxAttempts: 3},
		{name: "task type", taskType: "email.receive", payload: []byte("hello"), maxAttempts: 3},
		{name: "max attempts", taskType: "email.send", payload: []byte("hello"), maxAttempts: 4},
	}
	for _, test := range tests {
		test := test
		t.Run(test.name, func(t *testing.T) {
			repository := integrationRepository(t)
			now := time.Date(2026, time.August, 9, 7, 4, 5, 6, time.UTC)
			first := newSubmissionTask(t, "01J4T4SKP8M4V5KX7Y2Q3Z9ABC", "request-123", "email.send", []byte("hello"), 3, now)
			conflicting := newSubmissionTask(t, "01J4T4SKP8M4V5KX7Y2Q3Z9DEF", "request-123", test.taskType, test.payload, test.maxAttempts, now)
			if _, err := repository.Submit(t.Context(), first); err != nil {
				t.Fatalf("first Submit() error = %v, want nil", err)
			}
			if _, err := repository.Submit(t.Context(), conflicting); !errors.Is(err, ErrIdempotencyConflict) {
				t.Fatalf("conflicting Submit() error = %v, want errors.Is(..., ErrIdempotencyConflict)", err)
			}
			if got := taskCount(t, repository); got != 1 {
				t.Fatalf("task count = %d, want 1", got)
			}
		})
	}
}

func TestRepositorySubmitConcurrentDuplicatesCreateOneTask(t *testing.T) {
	repository := integrationRepository(t)
	const submissions = 16

	now := time.Date(2026, time.August, 9, 7, 4, 5, 6, time.UTC)
	type result struct {
		outcome SubmitOutcome
		err     error
	}
	results := make(chan result, submissions)
	var group sync.WaitGroup
	for index := range submissions {
		group.Add(1)
		go func(index int) {
			defer group.Done()
			task := newSubmissionTask(t, fmt.Sprintf("task-%02d", index), "request-123", "email.send", []byte("hello"), 3, now)
			outcome, err := repository.Submit(t.Context(), task)
			results <- result{outcome: outcome, err: err}
		}(index)
	}
	group.Wait()
	close(results)

	created := 0
	for result := range results {
		if result.err != nil {
			t.Fatalf("concurrent Submit() error = %v, want nil", result.err)
		}
		if result.outcome.Created {
			created++
		}
		if !result.outcome.Task.SameSubmission(domain.Submission{TaskType: "email.send", Payload: []byte("hello"), MaxAttempts: 3}) {
			t.Fatalf("concurrent Submit() task = %#v, want matching task", result.outcome.Task)
		}
	}
	if created != 1 {
		t.Fatalf("created outcomes = %d, want 1", created)
	}
	if got := taskCount(t, repository); got != 1 {
		t.Fatalf("task count = %d, want 1", got)
	}
}

func TestRepositorySubmitCancelledContextDoesNotCreateTask(t *testing.T) {
	repository := integrationRepository(t)
	task := newSubmissionTask(t, "01J4T4SKP8M4V5KX7Y2Q3Z9ABC", "request-123", "email.send", []byte("hello"), 3, time.Date(2026, time.August, 9, 7, 4, 5, 6, time.UTC))
	ctx, cancel := context.WithCancel(t.Context())
	cancel()

	if _, err := repository.Submit(ctx, task); !errors.Is(err, context.Canceled) {
		t.Fatalf("Submit() error = %v, want errors.Is(..., context.Canceled)", err)
	}
	if got := taskCount(t, repository); got != 0 {
		t.Fatalf("task count = %d, want 0", got)
	}
}

func TestRepositorySubmitRejectsPayloadAboveConfiguredLimitWithoutCreatingTask(t *testing.T) {
	repository := integrationRepositoryWithLimits(t, Limits{MaxPayloadBytes: 4, MaxResultBytes: 4, MaxErrorBytes: 4})
	task := newSubmissionTask(t, "01J4T4SKP8M4V5KX7Y2Q3Z9ABC", "request-123", "email.send", []byte("hello"), 3, time.Date(2026, time.August, 9, 7, 4, 5, 6, time.UTC))

	if _, err := repository.Submit(t.Context(), task); !errors.Is(err, ErrPayloadTooLarge) {
		t.Fatalf("Submit() error = %v, want errors.Is(..., ErrPayloadTooLarge)", err)
	}
	if got := taskCount(t, repository); got != 0 {
		t.Fatalf("task count = %d, want 0", got)
	}
}

func TestRepositoryCancelPendingTask(t *testing.T) {
	repository := integrationRepository(t)
	createdAt := time.Date(2026, time.August, 9, 7, 4, 5, 6, time.UTC)
	task := newSubmissionTask(t, "01J4T4SKP8M4V5KX7Y2Q3Z9ABC", "request-123", "email.send", []byte("hello"), 3, createdAt)
	if _, err := repository.Submit(t.Context(), task); err != nil {
		t.Fatalf("Submit() error = %v, want nil", err)
	}

	cancelledAt := createdAt.Add(time.Minute)
	got, err := repository.Cancel(t.Context(), task.ID, cancelledAt)
	if err != nil {
		t.Fatalf("Cancel() error = %v, want nil", err)
	}
	want := persistedTask(task)
	want.State = domain.Cancelled
	want.NextRunAt = nil
	want.UpdatedAt = cancelledAt.Truncate(time.Microsecond)
	want.Version = 1
	if !reflect.DeepEqual(got, want) {
		t.Fatalf("Cancel() task = %#v, want %#v", got, want)
	}

	again, err := repository.Cancel(t.Context(), task.ID, cancelledAt.Add(time.Minute))
	if err != nil {
		t.Fatalf("repeated Cancel() error = %v, want nil", err)
	}
	if !reflect.DeepEqual(again, got) {
		t.Fatalf("repeated Cancel() task = %#v, want unchanged task %#v", again, got)
	}
}

func TestRepositoryGetReportsUnknownTask(t *testing.T) {
	repository := integrationRepository(t)
	if _, err := repository.Get(t.Context(), "missing-task"); !errors.Is(err, ErrTaskNotFound) {
		t.Fatalf("Get() error = %v, want errors.Is(..., ErrTaskNotFound)", err)
	}
}

func TestRepositoryCancelDoesNotRollBackSucceededTask(t *testing.T) {
	repository := integrationRepository(t)
	createdAt := time.Date(2026, time.August, 9, 7, 4, 5, 6, time.UTC)
	task := newSubmissionTask(t, "01J4T4SKP8M4V5KX7Y2Q3Z9ABC", "request-123", "email.send", []byte("hello"), 3, createdAt)
	if _, err := repository.Submit(t.Context(), task); err != nil {
		t.Fatalf("Submit() error = %v, want nil", err)
	}
	succeededAt := createdAt.Add(time.Minute)
	if _, err := repository.db.ExecContext(t.Context(), `
		UPDATE tasks
		SET state = ?, next_run_at = NULL, updated_at = ?, version = version + 1
		WHERE task_id = ?`, domain.Succeeded, succeededAt, task.ID); err != nil {
		t.Fatalf("set task Succeeded: %v", err)
	}
	succeeded, err := repository.Get(t.Context(), task.ID)
	if err != nil {
		t.Fatalf("Get() error = %v, want nil", err)
	}

	got, err := repository.Cancel(t.Context(), task.ID, succeededAt.Add(time.Minute))
	if err != nil {
		t.Fatalf("Cancel() error = %v, want nil", err)
	}
	if !reflect.DeepEqual(got, succeeded) {
		t.Fatalf("Cancel() task = %#v, want unchanged Succeeded task %#v", got, succeeded)
	}
}

func TestRepositoryAcquireLeasesOnePendingTask(t *testing.T) {
	repository := integrationRepository(t)
	now := time.Date(2026, time.August, 9, 7, 4, 5, 6, time.UTC)
	task := newSubmissionTask(t, "01J4T4SKP8M4V5KX7Y2Q3Z9ABC", "request-123", "email.send", []byte("hello"), 3, now)
	if _, err := repository.Submit(t.Context(), task); err != nil {
		t.Fatalf("Submit() error = %v, want nil", err)
	}

	request := AcquireRequest{TaskTypes: []string{"email.send"}, LeaseOwner: "worker-1", LeaseDuration: time.Minute}
	got, err := repository.Acquire(t.Context(), request, now)
	if err != nil {
		t.Fatalf("Acquire() error = %v, want nil", err)
	}
	want := persistedTask(task)
	leaseOwner := request.LeaseOwner
	leaseExpiresAt := now.Add(request.LeaseDuration).Truncate(time.Microsecond)
	want.State = domain.Running
	want.Attempt = 1
	want.FencingToken = 1
	want.LeaseOwner = &leaseOwner
	want.LeaseExpiresAt = &leaseExpiresAt
	want.NextRunAt = nil
	want.UpdatedAt = now.Truncate(time.Microsecond)
	want.Version = 1
	if !reflect.DeepEqual(got, want) {
		t.Fatalf("Acquire() task = %#v, want %#v", got, want)
	}
	if _, err := repository.Acquire(t.Context(), request, now); !errors.Is(err, ErrNoTaskAvailable) {
		t.Fatalf("second Acquire() error = %v, want errors.Is(..., ErrNoTaskAvailable)", err)
	}
}

func TestRepositoryConcurrentAcquireLeasesTaskOnlyOnce(t *testing.T) {
	repository := integrationRepository(t)
	now := time.Date(2026, time.August, 9, 7, 4, 5, 6, time.UTC)
	task := newSubmissionTask(t, "01J4T4SKP8M4V5KX7Y2Q3Z9ABC", "request-123", "email.send", []byte("hello"), 3, now)
	if _, err := repository.Submit(t.Context(), task); err != nil {
		t.Fatalf("Submit() error = %v, want nil", err)
	}

	type outcome struct {
		task domain.Task
		err  error
	}
	start := make(chan struct{})
	outcomes := make(chan outcome, 2)
	var group sync.WaitGroup
	for worker := range 2 {
		group.Add(1)
		go func(worker int) {
			defer group.Done()
			<-start
			got, err := repository.Acquire(t.Context(), AcquireRequest{TaskTypes: []string{"email.send"}, LeaseOwner: fmt.Sprintf("worker-%d", worker), LeaseDuration: time.Minute}, now)
			outcomes <- outcome{task: got, err: err}
		}(worker)
	}
	close(start)
	group.Wait()
	close(outcomes)

	successes := 0
	for outcome := range outcomes {
		if outcome.err == nil {
			successes++
			if outcome.task.State != domain.Running || outcome.task.Attempt != 1 || outcome.task.FencingToken != 1 {
				t.Fatalf("Acquire() task = %#v, want running attempt/token 1", outcome.task)
			}
			continue
		}
		if !errors.Is(outcome.err, ErrNoTaskAvailable) {
			t.Fatalf("concurrent Acquire() error = %v, want errors.Is(..., ErrNoTaskAvailable)", outcome.err)
		}
	}
	if successes != 1 {
		t.Fatalf("successful acquisitions = %d, want 1", successes)
	}
}

func TestRepositoryRenewRequiresCurrentLease(t *testing.T) {
	repository := integrationRepository(t)
	now := time.Date(2026, time.August, 9, 7, 4, 5, 6, time.UTC)
	task := newSubmissionTask(t, "01J4T4SKP8M4V5KX7Y2Q3Z9ABC", "request-123", "email.send", []byte("hello"), 3, now)
	if _, err := repository.Submit(t.Context(), task); err != nil {
		t.Fatalf("Submit() error = %v, want nil", err)
	}
	acquired, err := repository.Acquire(t.Context(), AcquireRequest{TaskTypes: []string{"email.send"}, LeaseOwner: "worker-1", LeaseDuration: time.Minute}, now)
	if err != nil {
		t.Fatalf("Acquire() error = %v, want nil", err)
	}
	lease := LeaseRef{TaskID: acquired.ID, Attempt: acquired.Attempt, FencingToken: acquired.FencingToken, LeaseOwner: "worker-1"}

	renewedAt := now.Add(30 * time.Second)
	got, err := repository.Renew(t.Context(), lease, 2*time.Minute, renewedAt)
	if err != nil {
		t.Fatalf("Renew() error = %v, want nil", err)
	}
	want := acquired
	leaseExpiresAt := renewedAt.Add(2 * time.Minute).Truncate(time.Microsecond)
	want.LeaseExpiresAt = &leaseExpiresAt
	want.UpdatedAt = renewedAt.Truncate(time.Microsecond)
	want.Version = 2
	if !reflect.DeepEqual(got, want) {
		t.Fatalf("Renew() task = %#v, want %#v", got, want)
	}

	stale := lease
	stale.FencingToken++
	if _, err := repository.Renew(t.Context(), stale, time.Minute, renewedAt); !errors.Is(err, ErrLeaseInvalid) {
		t.Fatalf("stale Renew() error = %v, want errors.Is(..., ErrLeaseInvalid)", err)
	}
	afterStale, err := repository.Get(t.Context(), acquired.ID)
	if err != nil {
		t.Fatalf("Get() error = %v, want nil", err)
	}
	if !reflect.DeepEqual(afterStale, got) {
		t.Fatalf("task after stale Renew() = %#v, want unchanged %#v", afterStale, got)
	}
}

func TestRepositoryCompleteRequiresCurrentLeaseAndIsIdempotent(t *testing.T) {
	repository := integrationRepository(t)
	now := time.Date(2026, time.August, 9, 7, 4, 5, 6, time.UTC)
	task := newSubmissionTask(t, "01J4T4SKP8M4V5KX7Y2Q3Z9ABC", "request-123", "email.send", []byte("hello"), 3, now)
	if _, err := repository.Submit(t.Context(), task); err != nil {
		t.Fatalf("Submit() error = %v, want nil", err)
	}
	acquired, err := repository.Acquire(t.Context(), AcquireRequest{TaskTypes: []string{"email.send"}, LeaseOwner: "worker-1", LeaseDuration: time.Minute}, now)
	if err != nil {
		t.Fatalf("Acquire() error = %v, want nil", err)
	}
	lease := LeaseRef{TaskID: acquired.ID, Attempt: acquired.Attempt, FencingToken: acquired.FencingToken, LeaseOwner: "worker-1"}

	completedAt := now.Add(30 * time.Second)
	result := []byte("done")
	got, err := repository.Complete(t.Context(), lease, result, completedAt)
	if err != nil {
		t.Fatalf("Complete() error = %v, want nil", err)
	}
	want := acquired
	want.State = domain.Succeeded
	want.LeaseOwner = nil
	want.LeaseExpiresAt = nil
	want.NextRunAt = nil
	want.Result = result
	want.UpdatedAt = completedAt.Truncate(time.Microsecond)
	want.Version = 2
	if !reflect.DeepEqual(got, want) {
		t.Fatalf("Complete() task = %#v, want %#v", got, want)
	}

	again, err := repository.Complete(t.Context(), lease, append([]byte(nil), result...), completedAt.Add(time.Second))
	if err != nil {
		t.Fatalf("repeated Complete() error = %v, want nil", err)
	}
	if !reflect.DeepEqual(again, got) {
		t.Fatalf("repeated Complete() task = %#v, want unchanged %#v", again, got)
	}
	if _, err := repository.Complete(t.Context(), lease, []byte("different"), completedAt.Add(time.Second)); !errors.Is(err, ErrCompletionConflict) {
		t.Fatalf("conflicting Complete() error = %v, want errors.Is(..., ErrCompletionConflict)", err)
	}
	nextRunAt := completedAt.Add(time.Minute)
	if _, err := repository.Fail(t.Context(), FailRequest{Lease: lease, Retryable: true, LastError: []byte("late"), NextRunAt: &nextRunAt}, completedAt.Add(time.Second)); !errors.Is(err, ErrLeaseInvalid) {
		t.Fatalf("late Fail() error = %v, want errors.Is(..., ErrLeaseInvalid)", err)
	}

	stale := lease
	stale.FencingToken++
	if _, err := repository.Complete(t.Context(), stale, []byte("late"), completedAt.Add(time.Second)); !errors.Is(err, ErrLeaseInvalid) {
		t.Fatalf("stale Complete() error = %v, want errors.Is(..., ErrLeaseInvalid)", err)
	}
}

func TestRepositoryFailSchedulesRetryOrFinalFailure(t *testing.T) {
	t.Run("retryable failure with remaining attempts", func(t *testing.T) {
		repository := integrationRepository(t)
		now := time.Date(2026, time.August, 9, 7, 4, 5, 6, time.UTC)
		task := newSubmissionTask(t, "01J4T4SKP8M4V5KX7Y2Q3Z9ABC", "request-123", "email.send", []byte("hello"), 2, now)
		if _, err := repository.Submit(t.Context(), task); err != nil {
			t.Fatalf("Submit() error = %v, want nil", err)
		}
		acquired, err := repository.Acquire(t.Context(), AcquireRequest{TaskTypes: []string{"email.send"}, LeaseOwner: "worker-1", LeaseDuration: time.Minute}, now)
		if err != nil {
			t.Fatalf("Acquire() error = %v, want nil", err)
		}
		lease := LeaseRef{TaskID: acquired.ID, Attempt: acquired.Attempt, FencingToken: acquired.FencingToken, LeaseOwner: "worker-1"}

		failedAt := now.Add(30 * time.Second)
		nextRunAt := failedAt.Add(time.Minute)
		got, err := repository.Fail(t.Context(), FailRequest{Lease: lease, Retryable: true, LastError: []byte("temporary"), NextRunAt: &nextRunAt}, failedAt)
		if err != nil {
			t.Fatalf("Fail() error = %v, want nil", err)
		}
		want := acquired
		want.State = domain.RetryWaiting
		want.LeaseOwner = nil
		want.LeaseExpiresAt = nil
		want.NextRunAt = timePointer(nextRunAt.Truncate(time.Microsecond))
		want.LastError = []byte("temporary")
		want.UpdatedAt = failedAt.Truncate(time.Microsecond)
		want.Version = 2
		if !reflect.DeepEqual(got, want) {
			t.Fatalf("Fail() task = %#v, want %#v", got, want)
		}
	})

	t.Run("exhausted attempt is final even when retryable", func(t *testing.T) {
		repository := integrationRepository(t)
		now := time.Date(2026, time.August, 9, 7, 4, 5, 6, time.UTC)
		task := newSubmissionTask(t, "01J4T4SKP8M4V5KX7Y2Q3Z9ABC", "request-123", "email.send", []byte("hello"), 1, now)
		if _, err := repository.Submit(t.Context(), task); err != nil {
			t.Fatalf("Submit() error = %v, want nil", err)
		}
		acquired, err := repository.Acquire(t.Context(), AcquireRequest{TaskTypes: []string{"email.send"}, LeaseOwner: "worker-1", LeaseDuration: time.Minute}, now)
		if err != nil {
			t.Fatalf("Acquire() error = %v, want nil", err)
		}
		lease := LeaseRef{TaskID: acquired.ID, Attempt: acquired.Attempt, FencingToken: acquired.FencingToken, LeaseOwner: "worker-1"}

		nextRunAt := now.Add(time.Minute)
		got, err := repository.Fail(t.Context(), FailRequest{Lease: lease, Retryable: true, LastError: []byte("temporary"), NextRunAt: &nextRunAt}, now.Add(30*time.Second))
		if err != nil {
			t.Fatalf("Fail() error = %v, want nil", err)
		}
		if got.State != domain.Failed || got.NextRunAt != nil || got.LeaseOwner != nil || got.LeaseExpiresAt != nil {
			t.Fatalf("Fail() task = %#v, want final task without lease or next run", got)
		}
	})
}

func TestRepositoryFailIsIdempotentForSameLeaseAndError(t *testing.T) {
	repository := integrationRepository(t)
	now := time.Date(2026, time.August, 10, 7, 4, 5, 6, time.UTC)
	task := newSubmissionTask(t, "01J4T4SKP8M4V5KX7Y2Q3Z9ABC", "request-123", "email.send", []byte("hello"), 2, now)
	if _, err := repository.Submit(t.Context(), task); err != nil {
		t.Fatalf("Submit() error = %v, want nil", err)
	}
	acquired, err := repository.Acquire(t.Context(), AcquireRequest{TaskTypes: []string{"email.send"}, LeaseOwner: "worker-1", LeaseDuration: time.Minute}, now)
	if err != nil {
		t.Fatalf("Acquire() error = %v, want nil", err)
	}
	lease := LeaseRef{TaskID: acquired.ID, Attempt: acquired.Attempt, FencingToken: acquired.FencingToken, LeaseOwner: "worker-1"}
	failedAt := now.Add(30 * time.Second)
	nextRunAt := failedAt.Add(time.Minute)
	request := FailRequest{Lease: lease, Retryable: true, LastError: []byte("temporary"), NextRunAt: &nextRunAt}

	failed, err := repository.Fail(t.Context(), request, failedAt)
	if err != nil {
		t.Fatalf("Fail() error = %v, want nil", err)
	}
	again, err := repository.Fail(t.Context(), request, failedAt.Add(time.Second))
	if err != nil {
		t.Fatalf("repeated Fail() error = %v, want nil", err)
	}
	if !reflect.DeepEqual(again, failed) {
		t.Fatalf("repeated Fail() task = %#v, want unchanged %#v", again, failed)
	}
	conflicting := request
	conflicting.LastError = []byte("different")
	if _, err := repository.Fail(t.Context(), conflicting, failedAt.Add(time.Second)); !errors.Is(err, ErrFailureConflict) {
		t.Fatalf("conflicting Fail() error = %v, want errors.Is(..., ErrFailureConflict)", err)
	}
}

func TestRepositoryExpireLeasesRetriesThenFailsAndRejectsLateResult(t *testing.T) {
	repository := integrationRepository(t)
	now := time.Date(2026, time.August, 9, 7, 4, 5, 6, time.UTC)
	task := newSubmissionTask(t, "01J4T4SKP8M4V5KX7Y2Q3Z9ABC", "request-123", "email.send", []byte("hello"), 2, now)
	if _, err := repository.Submit(t.Context(), task); err != nil {
		t.Fatalf("Submit() error = %v, want nil", err)
	}
	request := AcquireRequest{TaskTypes: []string{"email.send"}, LeaseOwner: "worker-1", LeaseDuration: time.Minute}
	first, err := repository.Acquire(t.Context(), request, now)
	if err != nil {
		t.Fatalf("first Acquire() error = %v, want nil", err)
	}
	firstLease := LeaseRef{TaskID: first.ID, Attempt: first.Attempt, FencingToken: first.FencingToken, LeaseOwner: request.LeaseOwner}

	firstExpiry := now.Add(time.Minute)
	policy := domain.RetryPolicy{BaseBackoff: time.Minute, MaxBackoff: time.Minute}
	processed, err := repository.ExpireLeases(t.Context(), firstExpiry, policy, zeroJitter{}, 10)
	if err != nil {
		t.Fatalf("ExpireLeases() error = %v, want nil", err)
	}
	if processed != 1 {
		t.Fatalf("ExpireLeases() processed = %d, want 1", processed)
	}
	retrying, err := repository.Get(t.Context(), task.ID)
	if err != nil {
		t.Fatalf("Get() error = %v, want nil", err)
	}
	wantNextRunAt := firstExpiry.Truncate(time.Microsecond)
	if retrying.State != domain.RetryWaiting || retrying.NextRunAt == nil || !retrying.NextRunAt.Equal(wantNextRunAt) || retrying.LeaseOwner != nil || retrying.LeaseExpiresAt != nil {
		t.Fatalf("expired task = %#v, want retry waiting without lease at %s", retrying, wantNextRunAt)
	}

	second, err := repository.Acquire(t.Context(), request, firstExpiry)
	if err != nil {
		t.Fatalf("second Acquire() error = %v, want nil", err)
	}
	if second.Attempt != 2 || second.FencingToken != 2 || second.State != domain.Running {
		t.Fatalf("second acquisition = %#v, want running attempt/token 2", second)
	}
	if _, err := repository.Complete(t.Context(), firstLease, []byte("late"), firstExpiry); !errors.Is(err, ErrLeaseInvalid) {
		t.Fatalf("late Complete() error = %v, want errors.Is(..., ErrLeaseInvalid)", err)
	}
	afterLate, err := repository.Get(t.Context(), task.ID)
	if err != nil {
		t.Fatalf("Get() error = %v, want nil", err)
	}
	if !reflect.DeepEqual(afterLate, second) {
		t.Fatalf("task after late result = %#v, want unchanged current lease %#v", afterLate, second)
	}

	secondExpiry := firstExpiry.Add(time.Minute)
	processed, err = repository.ExpireLeases(t.Context(), secondExpiry, policy, zeroJitter{}, 10)
	if err != nil {
		t.Fatalf("second ExpireLeases() error = %v, want nil", err)
	}
	if processed != 1 {
		t.Fatalf("second ExpireLeases() processed = %d, want 1", processed)
	}
	failed, err := repository.Get(t.Context(), task.ID)
	if err != nil {
		t.Fatalf("Get() error = %v, want nil", err)
	}
	if failed.State != domain.Failed || failed.NextRunAt != nil || failed.LeaseOwner != nil || failed.LeaseExpiresAt != nil {
		t.Fatalf("exhausted expired task = %#v, want failed without lease or next run", failed)
	}
}

func TestRepositoryCancelAndCompleteHaveOneWinner(t *testing.T) {
	repository := integrationRepository(t)
	now := time.Date(2026, time.August, 9, 7, 4, 5, 6, time.UTC)
	task := newSubmissionTask(t, "01J4T4SKP8M4V5KX7Y2Q3Z9ABC", "request-123", "email.send", []byte("hello"), 3, now)
	if _, err := repository.Submit(t.Context(), task); err != nil {
		t.Fatalf("Submit() error = %v, want nil", err)
	}
	acquired, err := repository.Acquire(t.Context(), AcquireRequest{TaskTypes: []string{"email.send"}, LeaseOwner: "worker-1", LeaseDuration: time.Minute}, now)
	if err != nil {
		t.Fatalf("Acquire() error = %v, want nil", err)
	}
	lease := LeaseRef{TaskID: acquired.ID, Attempt: acquired.Attempt, FencingToken: acquired.FencingToken, LeaseOwner: "worker-1"}

	start := make(chan struct{})
	completeResult := make(chan error, 1)
	cancelResult := make(chan error, 1)
	go func() {
		<-start
		_, err := repository.Complete(t.Context(), lease, []byte("done"), now.Add(30*time.Second))
		completeResult <- err
	}()
	go func() {
		<-start
		_, err := repository.Cancel(t.Context(), task.ID, now.Add(30*time.Second))
		cancelResult <- err
	}()
	close(start)
	if err := <-cancelResult; err != nil {
		t.Fatalf("Cancel() error = %v, want nil", err)
	}
	if err := <-completeResult; err != nil && !errors.Is(err, ErrLeaseInvalid) {
		t.Fatalf("Complete() error = %v, want nil or errors.Is(..., ErrLeaseInvalid)", err)
	}

	final, err := repository.Get(t.Context(), task.ID)
	if err != nil {
		t.Fatalf("Get() error = %v, want nil", err)
	}
	if final.State != domain.Cancelled && final.State != domain.Succeeded {
		t.Fatalf("final state = %q, want Cancelled or Succeeded", final.State)
	}
	if final.Version != 2 {
		t.Fatalf("final version = %d, want 2 after acquire and one terminal transition", final.Version)
	}
}

func TestRepositoryRecoverablePageUsesStableNextRunAndTaskIDCursor(t *testing.T) {
	repository := integrationRepository(t)
	now := time.Date(2026, time.August, 10, 7, 4, 5, 6, time.UTC)
	first := newSubmissionTask(t, "01J4T4SKP8M4V5KX7Y2Q3Z9AAA", "recover-a", "email.send", []byte("first"), 3, now)
	second := newSubmissionTask(t, "01J4T4SKP8M4V5KX7Y2Q3Z9BBB", "recover-b", "email.send", []byte("second"), 3, now)
	cancelled := newSubmissionTask(t, "01J4T4SKP8M4V5KX7Y2Q3Z9CCC", "recover-c", "email.send", []byte("cancelled"), 3, now)
	for _, task := range []domain.Task{first, second, cancelled} {
		if _, err := repository.Submit(t.Context(), task); err != nil {
			t.Fatalf("Submit(%q) error = %v, want nil", task.ID, err)
		}
	}
	if _, err := repository.Cancel(t.Context(), cancelled.ID, now); err != nil {
		t.Fatalf("Cancel() error = %v, want nil", err)
	}

	page, cursor, err := repository.RecoverablePage(t.Context(), nil, 1)
	if err != nil {
		t.Fatalf("first RecoverablePage() error = %v, want nil", err)
	}
	if len(page) != 1 || page[0].ID != first.ID || cursor == nil {
		t.Fatalf("first page = %#v, cursor = %#v, want first task and cursor", page, cursor)
	}
	page, cursor, err = repository.RecoverablePage(t.Context(), cursor, 1)
	if err != nil {
		t.Fatalf("second RecoverablePage() error = %v, want nil", err)
	}
	if len(page) != 1 || page[0].ID != second.ID || cursor == nil {
		t.Fatalf("second page = %#v, cursor = %#v, want second task and cursor", page, cursor)
	}
	page, cursor, err = repository.RecoverablePage(t.Context(), cursor, 1)
	if err != nil {
		t.Fatalf("empty RecoverablePage() error = %v, want nil", err)
	}
	if len(page) != 0 || cursor != nil {
		t.Fatalf("empty page = %#v, cursor = %#v, want no tasks and nil cursor", page, cursor)
	}
}

func TestRepositoryStateCountsIncludesEveryState(t *testing.T) {
	repository := integrationRepository(t)
	now := time.Date(2026, time.August, 10, 8, 0, 0, 0, time.UTC)
	pending := newSubmissionTask(t, "01J4T4SKP8M4V5KX7Y2Q3Z9DDD", "state-pending", "email.send", nil, 1, now)
	cancelled := newSubmissionTask(t, "01J4T4SKP8M4V5KX7Y2Q3Z9EEE", "state-cancelled", "email.send", nil, 1, now)
	for _, task := range []domain.Task{pending, cancelled} {
		if _, err := repository.Submit(t.Context(), task); err != nil {
			t.Fatalf("Submit(%q) error = %v, want nil", task.ID, err)
		}
	}
	if _, err := repository.Cancel(t.Context(), cancelled.ID, now); err != nil {
		t.Fatalf("Cancel() error = %v, want nil", err)
	}

	counts, err := repository.StateCounts(t.Context())
	if err != nil {
		t.Fatalf("StateCounts() error = %v, want nil", err)
	}
	if counts[domain.Pending] != 1 || counts[domain.Cancelled] != 1 || counts[domain.Running] != 0 || counts[domain.Succeeded] != 0 || counts[domain.Failed] != 0 || counts[domain.RetryWaiting] != 0 {
		t.Fatalf("StateCounts() = %#v, want one pending, one cancelled, and zero for every other state", counts)
	}
}

func TestRepositoryPersistsTraceContextOutsideSubmissionIdentity(t *testing.T) {
	repository := integrationRepository(t)
	now := time.Date(2026, time.August, 12, 8, 0, 0, 0, time.UTC)
	task := newSubmissionTask(t, "01J4T4SKP8M4V5KX7Y2Q3Z9FFF", "trace-request", "email.send", []byte("payload"), 1, now)
	task.TraceParent = "00-4bf92f3577b34da6a3ce929d0e0e4736-00f067aa0ba902b7-01"
	task.TraceState = "vendor=value"
	created, err := repository.Submit(t.Context(), task)
	if err != nil {
		t.Fatalf("Submit() error = %v", err)
	}
	if created.Task.TraceParent != task.TraceParent || created.Task.TraceState != task.TraceState {
		t.Fatalf("created trace context = %q, %q", created.Task.TraceParent, created.Task.TraceState)
	}
	repeated := task
	repeated.TraceParent = "00-aaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaa-bbbbbbbbbbbbbbbb-01"
	got, err := repository.Submit(t.Context(), repeated)
	if err != nil || got.Created || got.Task.TraceParent != task.TraceParent || got.Task.TraceState != task.TraceState {
		t.Fatalf("repeated Submit() = %#v, %v; want original trace context", got, err)
	}
}

func TestRepositoryWritesOneAuditEventForEachAcceptedLifecycleMutation(t *testing.T) {
	repository := integrationRepository(t)
	now := time.Date(2026, time.August, 12, 9, 0, 0, 0, time.UTC)
	task := newSubmissionTask(t, "01J4T4SKP8M4V5KX7Y2Q3Z9AUD", "audit-request", "email.send", []byte("hello"), 2, now)
	if _, err := repository.Submit(t.Context(), task); err != nil {
		t.Fatalf("Submit() error = %v", err)
	}
	acquired, err := repository.Acquire(t.Context(), AcquireRequest{TaskTypes: []string{"email.send"}, LeaseOwner: "worker-1", LeaseDuration: time.Minute}, now)
	if err != nil {
		t.Fatalf("Acquire() error = %v", err)
	}
	lease := LeaseRef{TaskID: acquired.ID, Attempt: acquired.Attempt, FencingToken: acquired.FencingToken, LeaseOwner: "worker-1"}
	if _, err := repository.Renew(t.Context(), lease, time.Minute, now.Add(10*time.Second)); err != nil {
		t.Fatalf("Renew() error = %v", err)
	}
	if _, err := repository.Complete(t.Context(), lease, []byte("done"), now.Add(20*time.Second)); err != nil {
		t.Fatalf("Complete() error = %v", err)
	}
	if _, err := repository.Complete(t.Context(), lease, []byte("done"), now.Add(30*time.Second)); err != nil {
		t.Fatalf("repeated Complete() error = %v", err)
	}

	events := taskAuditEvents(t, repository, task.ID)
	if got, want := events, []auditEvent{
		{Type: "Submitted", State: domain.Pending, Attempt: 0, FencingToken: 0},
		{Type: "Acquired", State: domain.Running, Attempt: 1, FencingToken: 1},
		{Type: "Renewed", State: domain.Running, Attempt: 1, FencingToken: 1},
		{Type: "Succeeded", State: domain.Succeeded, Attempt: 1, FencingToken: 1},
	}; !reflect.DeepEqual(got, want) {
		t.Fatalf("audit events = %#v, want %#v", got, want)
	}
}

func TestRepositoryAuditsRetryAndLeaseExpiryWithoutRejectedLeaseEvents(t *testing.T) {
	repository := integrationRepository(t)
	now := time.Date(2026, time.August, 12, 9, 0, 0, 0, time.UTC)
	task := newSubmissionTask(t, "01J4T4SKP8M4V5KX7Y2Q3Z9AUE", "audit-retry", "email.send", nil, 3, now)
	if _, err := repository.Submit(t.Context(), task); err != nil {
		t.Fatalf("Submit() error = %v", err)
	}
	first, err := repository.Acquire(t.Context(), AcquireRequest{TaskTypes: []string{"email.send"}, LeaseOwner: "worker-1", LeaseDuration: time.Minute}, now)
	if err != nil {
		t.Fatalf("Acquire() error = %v", err)
	}
	firstLease := LeaseRef{TaskID: first.ID, Attempt: first.Attempt, FencingToken: first.FencingToken, LeaseOwner: "worker-1"}
	expiredAt := now.Add(time.Minute)
	if processed, err := repository.ExpireLeases(t.Context(), expiredAt, domain.RetryPolicy{BaseBackoff: time.Minute, MaxBackoff: time.Minute}, zeroJitter{}, 1); err != nil || processed != 1 {
		t.Fatalf("ExpireLeases() = %d, %v; want 1, nil", processed, err)
	}
	if _, err := repository.Complete(t.Context(), firstLease, []byte("late"), expiredAt); !errors.Is(err, ErrLeaseInvalid) {
		t.Fatalf("late Complete() error = %v, want ErrLeaseInvalid", err)
	}
	second, err := repository.Acquire(t.Context(), AcquireRequest{TaskTypes: []string{"email.send"}, LeaseOwner: "worker-1", LeaseDuration: time.Minute}, expiredAt)
	if err != nil {
		t.Fatalf("second Acquire() error = %v", err)
	}
	secondLease := LeaseRef{TaskID: second.ID, Attempt: second.Attempt, FencingToken: second.FencingToken, LeaseOwner: "worker-1"}
	nextRunAt := expiredAt.Add(time.Minute)
	if _, err := repository.Fail(t.Context(), FailRequest{Lease: secondLease, Retryable: true, LastError: []byte("temporary"), NextRunAt: &nextRunAt}, expiredAt.Add(time.Second)); err != nil {
		t.Fatalf("Fail() error = %v", err)
	}

	events := taskAuditEvents(t, repository, task.ID)
	if got, want := events, []auditEvent{
		{Type: "Submitted", State: domain.Pending, Attempt: 0, FencingToken: 0},
		{Type: "Acquired", State: domain.Running, Attempt: 1, FencingToken: 1},
		{Type: "LeaseExpired", State: domain.RetryWaiting, Attempt: 1, FencingToken: 1},
		{Type: "Acquired", State: domain.Running, Attempt: 2, FencingToken: 2},
		{Type: "RetryWaiting", State: domain.RetryWaiting, Attempt: 2, FencingToken: 2},
	}; !reflect.DeepEqual(got, want) {
		t.Fatalf("audit events = %#v, want %#v", got, want)
	}
}

func TestRepositoryAuditsAcceptedCancelOnlyOnce(t *testing.T) {
	repository := integrationRepository(t)
	now := time.Date(2026, time.August, 12, 9, 0, 0, 0, time.UTC)
	task := newSubmissionTask(t, "01J4T4SKP8M4V5KX7Y2Q3Z9AUF", "audit-cancel", "email.send", nil, 1, now)
	if _, err := repository.Submit(t.Context(), task); err != nil {
		t.Fatalf("Submit() error = %v", err)
	}
	if _, err := repository.Cancel(t.Context(), task.ID, now.Add(time.Second)); err != nil {
		t.Fatalf("Cancel() error = %v", err)
	}
	if _, err := repository.Cancel(t.Context(), task.ID, now.Add(2*time.Second)); err != nil {
		t.Fatalf("repeated Cancel() error = %v", err)
	}

	events := taskAuditEvents(t, repository, task.ID)
	if got, want := events, []auditEvent{
		{Type: "Submitted", State: domain.Pending, Attempt: 0, FencingToken: 0},
		{Type: "Cancelled", State: domain.Cancelled, Attempt: 0, FencingToken: 0},
	}; !reflect.DeepEqual(got, want) {
		t.Fatalf("audit events = %#v, want %#v", got, want)
	}
}

func newSubmissionTask(t *testing.T, taskID, idempotencyKey, taskType string, payload []byte, maxAttempts domain.Attempt, now time.Time) domain.Task {
	t.Helper()
	task, err := domain.NewTaskFromSubmission(domain.Submission{
		TaskID:         taskID,
		IdempotencyKey: idempotencyKey,
		TaskType:       taskType,
		Payload:        payload,
		MaxAttempts:    maxAttempts,
	}, now)
	if err != nil {
		t.Fatal(err)
	}
	return task
}

func timePointer(value time.Time) *time.Time {
	return &value
}

type zeroJitter struct{}

func (zeroJitter) Duration(time.Duration) time.Duration {
	return 0
}

func taskCount(t *testing.T, repository *Repository) int {
	t.Helper()
	var count int
	if err := repository.db.QueryRowContext(t.Context(), "SELECT COUNT(*) FROM tasks").Scan(&count); err != nil {
		t.Fatalf("count tasks: %v", err)
	}
	return count
}

func persistedTask(task domain.Task) domain.Task {
	task.CreatedAt = task.CreatedAt.Truncate(time.Microsecond)
	task.UpdatedAt = task.UpdatedAt.Truncate(time.Microsecond)
	if task.LeaseExpiresAt != nil {
		leaseExpiresAt := task.LeaseExpiresAt.Truncate(time.Microsecond)
		task.LeaseExpiresAt = &leaseExpiresAt
	}
	if task.NextRunAt != nil {
		nextRunAt := task.NextRunAt.Truncate(time.Microsecond)
		task.NextRunAt = &nextRunAt
	}
	return task
}

type auditEvent struct {
	Type         string
	State        domain.State
	Attempt      domain.Attempt
	FencingToken domain.FencingToken
}

func taskAuditEvents(t *testing.T, repository *Repository, taskID string) []auditEvent {
	t.Helper()
	rows, err := repository.db.QueryContext(t.Context(), `
SELECT event_type, state, attempt, fencing_token
FROM task_attempts
WHERE task_id = ?
ORDER BY audit_id`, taskID)
	if err != nil {
		t.Fatalf("query task audit events: %v", err)
	}
	defer rows.Close()
	var events []auditEvent
	for rows.Next() {
		var event auditEvent
		if err := rows.Scan(&event.Type, &event.State, &event.Attempt, &event.FencingToken); err != nil {
			t.Fatalf("scan task audit event: %v", err)
		}
		events = append(events, event)
	}
	if err := rows.Err(); err != nil {
		t.Fatalf("iterate task audit events: %v", err)
	}
	return events
}
