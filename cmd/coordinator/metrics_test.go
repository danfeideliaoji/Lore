package main

import (
	"bytes"
	"log/slog"
	"strings"
	"testing"
	"time"

	"task-platform/internal/domain"
	"task-platform/internal/observability"
)

func TestCoordinatorObserverLogsOnlySafeTaskFacts(t *testing.T) {
	var output bytes.Buffer
	registry := observability.NewRegistry()
	observer := newCoordinatorObserver(slog.New(slog.NewJSONHandler(&output, nil)), registry)
	observer.TaskOperation("complete", domain.Task{
		ID:             "secret-task-id",
		IdempotencyKey: "secret-idempotency-key",
		Payload:        []byte("secret-payload"),
		Result:         []byte("secret-result"),
		LastError:      []byte("secret-error"),
		State:          domain.Succeeded,
		Attempt:        2,
		FencingToken:   3,
	})
	text := output.String()
	for _, want := range []string{`"operation":"complete"`, `"state":"Succeeded"`, `"attempt":2`, `"fencing_token":3`} {
		if !strings.Contains(text, want) {
			t.Fatalf("log missing %q: %s", want, text)
		}
	}
	for _, forbidden := range []string{"secret-task-id", "secret-idempotency-key", "secret-payload", "secret-result", "secret-error"} {
		if strings.Contains(text, forbidden) {
			t.Fatalf("log contains sensitive task data %q: %s", forbidden, text)
		}
	}
}

func TestCoordinatorObserverRecordsFirstAttemptScheduleDelay(t *testing.T) {
	registry := observability.NewRegistry()
	observer := newCoordinatorObserver(slog.New(slog.NewJSONHandler(&bytes.Buffer{}, nil)), registry)
	now := time.Now().UTC()
	observer.TaskOperation("acquire", domain.Task{State: domain.Running, Attempt: 1, CreatedAt: now, UpdatedAt: now.Add(25 * time.Millisecond)})
	var output bytes.Buffer
	if err := registry.WritePrometheus(&output); err != nil {
		t.Fatal(err)
	}
	if !strings.Contains(output.String(), "task_platform_schedule_delay_milliseconds_sum 25") {
		t.Fatalf("metrics = %s, want initial scheduling delay", output.String())
	}
}
