package lifecycle

import (
	"context"
	"errors"
	"testing"
	"time"
)

func TestGroupStartsFixedTasksAndWaitsForCancellation(t *testing.T) {
	started := make(chan string, 2)
	exited := make(chan string, 2)
	group := Start(t.Context(),
		func(ctx context.Context) error {
			started <- "first"
			<-ctx.Done()
			exited <- "first"
			return nil
		},
		func(ctx context.Context) error {
			started <- "second"
			<-ctx.Done()
			exited <- "second"
			return errors.New("second stopped")
		},
	)
	for range 2 {
		select {
		case <-started:
		case <-time.After(time.Second):
			t.Fatal("task was not started")
		}
	}
	group.Stop()
	results := group.Wait()
	if len(results) != 1 || results[0].Error() != "second stopped" {
		t.Fatalf("Wait() errors = %v, want second task error", results)
	}
	for range 2 {
		select {
		case <-exited:
		case <-time.After(time.Second):
			t.Fatal("Wait() returned before every task exited")
		}
	}
}
