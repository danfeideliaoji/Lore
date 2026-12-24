package domain

import (
	"errors"
	"math"
	"testing"
	"time"
)

func TestValidateTransition(t *testing.T) {
	t.Parallel()

	states := []State{Pending, Running, RetryWaiting, Succeeded, Failed, Cancelled}
	allowed := map[State]map[State]bool{
		Pending: {
			Running:   true,
			Cancelled: true,
		},
		Running: {
			Succeeded:    true,
			RetryWaiting: true,
			Failed:       true,
			Cancelled:    true,
		},
		RetryWaiting: {
			Running:   true,
			Cancelled: true,
		},
	}

	for _, from := range states {
		for _, to := range states {
			from, to := from, to
			t.Run(string(from)+"_to_"+string(to), func(t *testing.T) {
				t.Parallel()

				err := ValidateTransition(from, to)
				if allowed[from][to] {
					if err != nil {
						t.Fatalf("ValidateTransition(%q, %q) error = %v, want nil", from, to, err)
					}
					return
				}
				if !errors.Is(err, ErrInvalidTransition) {
					t.Fatalf("ValidateTransition(%q, %q) error = %v, want errors.Is(..., ErrInvalidTransition)", from, to, err)
				}
			})
		}
	}
}

func TestCounters(t *testing.T) {
	t.Parallel()

	t.Run("attempt increments unless it overflows", func(t *testing.T) {
		t.Parallel()

		got, err := Attempt(41).Next()
		if err != nil {
			t.Fatalf("Attempt.Next() error = %v, want nil", err)
		}
		if got != 42 {
			t.Fatalf("Attempt.Next() = %d, want 42", got)
		}

		_, err = Attempt(math.MaxUint64).Next()
		if !errors.Is(err, ErrCounterOverflow) {
			t.Fatalf("Attempt(math.MaxUint64).Next() error = %v, want errors.Is(..., ErrCounterOverflow)", err)
		}
	})

	t.Run("fencing token increments unless it overflows", func(t *testing.T) {
		t.Parallel()

		got, err := FencingToken(7).Next()
		if err != nil {
			t.Fatalf("FencingToken.Next() error = %v, want nil", err)
		}
		if got != 8 {
			t.Fatalf("FencingToken.Next() = %d, want 8", got)
		}

		_, err = FencingToken(math.MaxUint64).Next()
		if !errors.Is(err, ErrCounterOverflow) {
			t.Fatalf("FencingToken(math.MaxUint64).Next() error = %v, want errors.Is(..., ErrCounterOverflow)", err)
		}
	})
}

func TestNewTaskFromSubmissionCopiesPayloadAndInitializesTask(t *testing.T) {
	t.Parallel()

	payload := []byte("hello")
	now := time.Date(2026, time.August, 9, 15, 4, 5, 6, time.FixedZone("UTC+8", 8*60*60))
	task, err := NewTaskFromSubmission(Submission{
		TaskID:         "task-123",
		IdempotencyKey: "request-123",
		TaskType:       "email.send",
		Payload:        payload,
		MaxAttempts:    3,
	}, now)
	if err != nil {
		t.Fatalf("NewTaskFromSubmission() error = %v, want nil", err)
	}

	payload[0] = 'H'
	if got := string(task.Payload); got != "hello" {
		t.Fatalf("task payload = %q, want independent copy %q", got, "hello")
	}
	if task.ID != "task-123" || task.IdempotencyKey != "request-123" || task.Type != "email.send" {
		t.Fatalf("unexpected submission fields: %#v", task)
	}
	if task.State != Pending || task.Attempt != 0 || task.FencingToken != 0 || task.MaxAttempts != 3 {
		t.Fatalf("unexpected initial task: %#v", task)
	}
	if task.NextRunAt == nil || !task.NextRunAt.Equal(now.UTC()) || task.NextRunAt.Location() != time.UTC {
		t.Fatalf("NextRunAt = %v, want UTC %s", task.NextRunAt, now.UTC())
	}
	if task.PayloadHash == ([32]byte{}) {
		t.Fatal("PayloadHash must be populated")
	}
}

func TestNewTaskFromSubmissionNormalizesEmptyPayload(t *testing.T) {
	t.Parallel()

	task, err := NewTaskFromSubmission(Submission{
		TaskID:         "task-empty-payload",
		IdempotencyKey: "request-empty-payload",
		TaskType:       "email.send",
		MaxAttempts:    1,
	}, time.Now())
	if err != nil {
		t.Fatalf("NewTaskFromSubmission() error = %v, want nil", err)
	}
	if task.Payload == nil {
		t.Fatal("task payload = nil, want a non-nil empty payload suitable for persistence")
	}
	if len(task.Payload) != 0 {
		t.Fatalf("task payload length = %d, want 0", len(task.Payload))
	}
}

func TestNewTaskFromSubmissionRejectsInvalidInput(t *testing.T) {
	t.Parallel()

	valid := Submission{
		TaskID:         "task-123",
		IdempotencyKey: "request-123",
		TaskType:       "email.send",
		Payload:        []byte("hello"),
		MaxAttempts:    1,
	}
	tests := []struct {
		name  string
		input Submission
	}{
		{name: "empty task ID", input: func() Submission { copy := valid; copy.TaskID = ""; return copy }()},
		{name: "empty idempotency key", input: func() Submission { copy := valid; copy.IdempotencyKey = ""; return copy }()},
		{name: "empty task type", input: func() Submission { copy := valid; copy.TaskType = ""; return copy }()},
		{name: "zero max attempts", input: func() Submission { copy := valid; copy.MaxAttempts = 0; return copy }()},
	}

	for _, tt := range tests {
		tt := tt
		t.Run(tt.name, func(t *testing.T) {
			t.Parallel()

			_, err := NewTaskFromSubmission(tt.input, time.Time{})
			if !errors.Is(err, ErrInvalidSubmission) {
				t.Fatalf("NewTaskFromSubmission() error = %v, want errors.Is(..., ErrInvalidSubmission)", err)
			}
		})
	}
}

func TestTaskSameSubmissionComparesTheCompleteLogicalTask(t *testing.T) {
	t.Parallel()

	input := Submission{
		TaskID:         "task-123",
		IdempotencyKey: "request-123",
		TaskType:       "email.send",
		Payload:        []byte("hello"),
		MaxAttempts:    3,
	}
	task, err := NewTaskFromSubmission(input, time.Date(2026, time.August, 9, 7, 0, 0, 0, time.UTC))
	if err != nil {
		t.Fatal(err)
	}

	if !task.SameSubmission(Submission{TaskType: "email.send", Payload: []byte("hello"), MaxAttempts: 3}) {
		t.Fatal("SameSubmission() = false, want true for equal bytes in a different slice")
	}
	for _, other := range []Submission{
		{TaskType: "email.send", Payload: []byte("HELLO"), MaxAttempts: 3},
		{TaskType: "email.receive", Payload: []byte("hello"), MaxAttempts: 3},
		{TaskType: "email.send", Payload: []byte("hello"), MaxAttempts: 4},
	} {
		if task.SameSubmission(other) {
			t.Fatalf("SameSubmission(%#v) = true, want false", other)
		}
	}
}
