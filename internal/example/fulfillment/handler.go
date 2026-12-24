package fulfillment

import (
	"context"
	"encoding/json"
	"fmt"
	"io"
	"strings"

	"task-platform/internal/domain"
	"task-platform/internal/worker"
)

type payload struct {
	OrderID        string `json:"order_id"`
	FulfillmentRef string `json:"fulfillment_ref"`
}

// NewHandler adapts a fulfillment Store to the static Worker Handler registry.
func NewHandler(store Store) (worker.Handler, error) {
	if store == nil {
		return nil, ErrInvalidStore
	}
	return func(ctx context.Context, task domain.Task) ([]byte, error) {
		input, err := parsePayload(task.Payload)
		if err != nil {
			return nil, err
		}
		outcome, err := store.Apply(ctx, Command{
			OrderID:        input.OrderID,
			FulfillmentRef: input.FulfillmentRef,
			TaskID:         task.ID,
			FencingToken:   task.FencingToken,
		})
		if err != nil {
			return nil, err
		}
		result, err := json.Marshal(outcome)
		if err != nil {
			return nil, fmt.Errorf("marshal fulfillment outcome: %w", err)
		}
		return result, nil
	}, nil
}

func parsePayload(raw []byte) (payload, error) {
	decoder := json.NewDecoder(strings.NewReader(string(raw)))
	decoder.DisallowUnknownFields()
	var input payload
	if err := decoder.Decode(&input); err != nil {
		return payload{}, fmt.Errorf("decode fulfillment payload: %w", ErrInvalidPayload)
	}
	if err := decoder.Decode(&struct{}{}); err != io.EOF {
		return payload{}, fmt.Errorf("multiple fulfillment payload values: %w", ErrInvalidPayload)
	}
	input.OrderID = strings.TrimSpace(input.OrderID)
	input.FulfillmentRef = strings.TrimSpace(input.FulfillmentRef)
	if input.OrderID == "" || len(input.OrderID) > maxOrderIDLength || input.FulfillmentRef == "" || len(input.FulfillmentRef) > maxFulfillmentRefLength {
		return payload{}, fmt.Errorf("fulfillment fields: %w", ErrInvalidPayload)
	}
	return input, nil
}
