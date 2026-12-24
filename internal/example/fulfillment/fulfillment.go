// Package fulfillment contains a fenced, idempotent order-fulfillment example.
package fulfillment

import (
	"context"
	"errors"

	"task-platform/internal/domain"
)

var (
	// ErrInvalidPayload indicates that an order.fulfill.v1 payload is malformed.
	ErrInvalidPayload = errors.New("invalid fulfillment payload")
	// ErrInvalidCommand indicates that a caller did not provide a complete business command.
	ErrInvalidCommand = errors.New("invalid fulfillment command")
	// ErrInvalidStore indicates that the Handler or MySQL store was constructed without a dependency.
	ErrInvalidStore = errors.New("invalid fulfillment store")
	// ErrStaleFencing indicates a downstream side effect was rejected because a newer token won.
	ErrStaleFencing = errors.New("stale fulfillment fencing token")
	// ErrFulfillmentConflict indicates one order was submitted with incompatible fulfillment data.
	ErrFulfillmentConflict = errors.New("fulfillment conflict")
)

const (
	maxOrderIDLength        = 128
	maxFulfillmentRefLength = 255
)

// Command carries the business idempotency key and the task lease fence to the side effect store.
type Command struct {
	OrderID        string
	FulfillmentRef string
	TaskID         string
	FencingToken   domain.FencingToken
}

// Outcome is the successful, non-sensitive Handler result persisted on the task.
type Outcome struct {
	OrderID      string              `json:"order_id"`
	Status       string              `json:"status"`
	FencingToken domain.FencingToken `json:"fencing_token"`
}

// Store applies one business fulfillment effect.
type Store interface {
	Apply(context.Context, Command) (Outcome, error)
}
