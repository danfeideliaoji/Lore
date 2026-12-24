package studio

import (
	"context"
	"errors"
	"net/http"
	"testing"
	"time"
)

func TestModelRetryDelayAndCancellation(t *testing.T) {
	now := time.Date(2026, 10, 20, 0, 0, 0, 0, time.UTC)
	for _, c := range []struct {
		value string
		want  time.Duration
	}{
		{"0", 0}, {"25", 25 * time.Second}, {"", time.Minute}, {"garbage", time.Minute}, {"-1", time.Minute},
		{now.Add(20 * time.Second).Format(http.TimeFormat), 20 * time.Second}, {now.Add(-time.Second).Format(http.TimeFormat), 0},
	} {
		if got := modelRetryDelay(c.value, now); got != c.want {
			t.Errorf("%q got=%v want=%v", c.value, got, c.want)
		}
	}
	ctx, cancel := context.WithCancel(context.Background())
	cancel()
	if err := waitModelRateLimit(ctx, time.Minute); !errors.Is(err, context.Canceled) {
		t.Fatal("canceled wait did not stop", err)
	}
	ctx, cancel = context.WithTimeout(context.Background(), time.Second)
	defer cancel()
	if err := waitModelRateLimit(ctx, time.Minute); !errors.Is(err, context.DeadlineExceeded) {
		t.Fatal("retry exceeded remaining action deadline", err)
	}
}
