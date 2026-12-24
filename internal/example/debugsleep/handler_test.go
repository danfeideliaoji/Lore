package debugsleep

import (
	"context"
	"errors"
	"testing"
	"time"

	"task-platform/internal/domain"
	"task-platform/internal/worker"
)

func TestHandlerReturnsConfiguredResultAfterDelay(t *testing.T) {
	var waited time.Duration
	handler := New(func(_ context.Context, delay time.Duration) error {
		waited = delay
		return nil
	})

	result, err := handler(t.Context(), domain.Task{Payload: []byte(`{"delay":"20s","result":"fault-lab"}`)})
	if err != nil {
		t.Fatalf("Handler() error = %v", err)
	}
	if waited != 20*time.Second || string(result) != "fault-lab" {
		t.Fatalf("Handler() = %q after %s, want fault-lab after 20s", result, waited)
	}
}

func TestHandlerStopsWhenContextIsCancelled(t *testing.T) {
	ctx, cancel := context.WithCancel(t.Context())
	cancel()

	_, err := New(nil)(ctx, domain.Task{Payload: []byte(`{"delay":"1s","result":"unused"}`)})
	if !errors.Is(err, context.Canceled) {
		t.Fatalf("Handler() error = %v, want context.Canceled", err)
	}
}

func TestHandlerRejectsInvalidPayloadPermanently(t *testing.T) {
	tests := []string{
		`{}`,
		`{"delay":"0s","result":"x"}`,
		`{"delay":"2m1s","result":"x"}`,
		`{"delay":"1s","result":""}`,
		`{"delay":"1s","result":"x","extra":true}`,
		`{"delay":"1s","result":"x"} {}`,
		`not-json`,
	}
	for _, payload := range tests {
		t.Run(payload, func(t *testing.T) {
			_, err := New(func(context.Context, time.Duration) error {
				t.Fatal("invalid payload reached wait function")
				return nil
			})(t.Context(), domain.Task{Payload: []byte(payload)})
			if err == nil || !worker.IsPermanent(err) {
				t.Fatalf("Handler() error = %v, want permanent error", err)
			}
		})
	}
}
