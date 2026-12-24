package studio

import (
	"context"
	"net/http"
	"strconv"
	"strings"
	"time"
)

type modelRateLimit struct {
	message string
	delay   time.Duration
}

func (e *modelRateLimit) Error() string { return e.message }

// now is explicit so HTTP-date handling can be checked without wall-clock waits.
func modelRetryDelay(value string, now time.Time) time.Duration {
	value = strings.TrimSpace(value)
	if seconds, err := strconv.ParseUint(value, 10, 32); err == nil {
		return time.Duration(seconds) * time.Second
	}
	if at, err := http.ParseTime(value); err == nil {
		if delay := at.Sub(now); delay > 0 {
			return delay
		}
		return 0
	}
	return time.Minute
}

func waitModelRateLimit(ctx context.Context, delay time.Duration) error {
	if err := ctx.Err(); err != nil {
		return err
	}
	if deadline, ok := ctx.Deadline(); ok && time.Until(deadline) <= delay {
		return context.DeadlineExceeded
	}
	timer := time.NewTimer(delay)
	defer timer.Stop()
	select {
	case <-ctx.Done():
		return ctx.Err()
	case <-timer.C:
		return nil
	}
}
