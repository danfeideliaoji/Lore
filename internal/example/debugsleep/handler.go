// Package debugsleep provides a bounded development Handler for failure labs.
package debugsleep

import (
	"bytes"
	"context"
	"encoding/json"
	"errors"
	"io"
	"time"

	"task-platform/internal/domain"
	"task-platform/internal/worker"
)

// MaxDelay keeps the development Handler bounded even when a caller supplies
// an otherwise valid duration.
const MaxDelay = 2 * time.Minute

// WaitFunc waits for a requested delay or returns when its context is done.
type WaitFunc func(context.Context, time.Duration) error

type request struct {
	Delay  string `json:"delay"`
	Result string `json:"result"`
}

// New constructs the static debug.sleep.v1 development Handler.
func New(wait WaitFunc) worker.Handler {
	if wait == nil {
		wait = waitContext
	}
	return func(ctx context.Context, task domain.Task) ([]byte, error) {
		var input request
		decoder := json.NewDecoder(bytes.NewReader(task.Payload))
		decoder.DisallowUnknownFields()
		if err := decoder.Decode(&input); err != nil {
			return nil, worker.Permanent(errors.New("invalid debug sleep payload"))
		}
		if err := decoder.Decode(&struct{}{}); err != io.EOF {
			return nil, worker.Permanent(errors.New("invalid debug sleep payload"))
		}
		delay, err := time.ParseDuration(input.Delay)
		if err != nil || delay <= 0 || delay > MaxDelay || input.Result == "" {
			return nil, worker.Permanent(errors.New("invalid debug sleep request"))
		}
		if err := wait(ctx, delay); err != nil {
			return nil, err
		}
		return []byte(input.Result), nil
	}
}

func waitContext(ctx context.Context, delay time.Duration) error {
	timer := time.NewTimer(delay)
	defer timer.Stop()
	select {
	case <-timer.C:
		return nil
	case <-ctx.Done():
		return ctx.Err()
	}
}
