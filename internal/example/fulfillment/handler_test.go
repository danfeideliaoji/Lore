package fulfillment

import (
	"context"
	"errors"
	"testing"

	"task-platform/internal/domain"
)

func TestHandlerPassesBusinessIdempotencyKeyAndFencingToken(t *testing.T) {
	store := &recordingStore{outcome: Outcome{OrderID: "order-1", Status: "fulfilled", FencingToken: 7}}
	handler, err := NewHandler(store)
	if err != nil {
		t.Fatalf("NewHandler() error = %v", err)
	}
	task := domain.Task{
		ID:           "01J4T4SKP8M4V5KX7Y2Q3Z9ABC",
		FencingToken: 7,
		Payload:      []byte(`{"order_id":"order-1","fulfillment_ref":"shipment-1"}`),
	}
	result, err := handler(t.Context(), task)
	if err != nil {
		t.Fatalf("handler() error = %v", err)
	}
	if want := `{"order_id":"order-1","status":"fulfilled","fencing_token":7}`; string(result) != want {
		t.Fatalf("handler() result = %q, want %q", result, want)
	}
	if want := (Command{OrderID: "order-1", FulfillmentRef: "shipment-1", TaskID: task.ID, FencingToken: task.FencingToken}); store.command != want {
		t.Fatalf("Store command = %#v, want %#v", store.command, want)
	}
}

func TestHandlerRejectsInvalidPayload(t *testing.T) {
	handler, err := NewHandler(&recordingStore{})
	if err != nil {
		t.Fatalf("NewHandler() error = %v", err)
	}
	for _, payload := range [][]byte{
		[]byte(`not-json`),
		[]byte(`{"fulfillment_ref":"shipment-1"}`),
		[]byte(`{"order_id":"order-1"}`),
		[]byte(`{"order_id":" ","fulfillment_ref":"shipment-1"}`),
	} {
		if _, err := handler(t.Context(), domain.Task{Payload: payload}); err == nil {
			t.Fatalf("handler(%q) error = nil, want invalid payload rejection", payload)
		}
	}
}

func TestHandlerPreservesStoreErrorAndContext(t *testing.T) {
	want := errors.New("database unavailable")
	store := &recordingStore{err: want}
	handler, err := NewHandler(store)
	if err != nil {
		t.Fatalf("NewHandler() error = %v", err)
	}
	ctx := context.WithValue(t.Context(), contextKey("request"), "value")
	_, err = handler(ctx, domain.Task{Payload: []byte(`{"order_id":"order-1","fulfillment_ref":"shipment-1"}`)})
	if !errors.Is(err, want) {
		t.Fatalf("handler() error = %v, want %v", err, want)
	}
	if store.context != ctx {
		t.Fatal("Store did not receive the Handler context")
	}
}

type recordingStore struct {
	command Command
	context context.Context
	outcome Outcome
	err     error
}

func (s *recordingStore) Apply(ctx context.Context, command Command) (Outcome, error) {
	s.context = ctx
	s.command = command
	return s.outcome, s.err
}

type contextKey string
