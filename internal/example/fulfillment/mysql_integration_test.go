package fulfillment

import (
	"errors"
	"sync"
	"testing"

	"task-platform/internal/domain"
)

func TestMySQLStoreCreatesAndRepeatsFulfillment(t *testing.T) {
	store := integrationStore(t)
	command := testCommand("order-1", "shipment-1", "01J4T4SKP8M4V5KX7Y2Q3Z9AAA", 1)
	first, err := store.Apply(t.Context(), command)
	if err != nil {
		t.Fatalf("first Apply() error = %v", err)
	}
	if first != (Outcome{OrderID: "order-1", Status: "fulfilled", FencingToken: 1}) {
		t.Fatalf("first Apply() = %#v", first)
	}
	second, err := store.Apply(t.Context(), command)
	if err != nil {
		t.Fatalf("repeated Apply() error = %v", err)
	}
	if second != first {
		t.Fatalf("repeated Apply() = %#v, want %#v", second, first)
	}
	if got := readFulfillment(t, store, "order-1"); got != (storedFulfillment{OrderID: "order-1", FulfillmentRef: "shipment-1", TaskID: command.TaskID, FencingToken: 1}) {
		t.Fatalf("stored fulfillment = %#v", got)
	}
}

func TestMySQLStoreAdvancesFencingAndRejectsLateToken(t *testing.T) {
	store := integrationStore(t)
	first := testCommand("order-1", "shipment-1", "01J4T4SKP8M4V5KX7Y2Q3Z9AAA", 1)
	current := testCommand("order-1", "shipment-1", "01J4T4SKP8M4V5KX7Y2Q3Z9BBB", 2)
	if _, err := store.Apply(t.Context(), first); err != nil {
		t.Fatalf("first Apply() error = %v", err)
	}
	if got, err := store.Apply(t.Context(), current); err != nil || got.FencingToken != 2 {
		t.Fatalf("current Apply() = %#v, %v; want token 2", got, err)
	}
	if _, err := store.Apply(t.Context(), first); !errors.Is(err, ErrStaleFencing) {
		t.Fatalf("late Apply() error = %v, want ErrStaleFencing", err)
	}
	if got := readFulfillment(t, store, "order-1"); got != (storedFulfillment{OrderID: "order-1", FulfillmentRef: "shipment-1", TaskID: current.TaskID, FencingToken: 2}) {
		t.Fatalf("stored fulfillment after stale call = %#v", got)
	}
}

func TestMySQLStoreRejectsConflictingBusinessIntent(t *testing.T) {
	store := integrationStore(t)
	if _, err := store.Apply(t.Context(), testCommand("order-1", "shipment-1", "01J4T4SKP8M4V5KX7Y2Q3Z9AAA", 1)); err != nil {
		t.Fatalf("first Apply() error = %v", err)
	}
	_, err := store.Apply(t.Context(), testCommand("order-1", "shipment-2", "01J4T4SKP8M4V5KX7Y2Q3Z9BBB", 2))
	if !errors.Is(err, ErrFulfillmentConflict) {
		t.Fatalf("conflicting Apply() error = %v, want ErrFulfillmentConflict", err)
	}
	if got := readFulfillment(t, store, "order-1"); got.FulfillmentRef != "shipment-1" || got.FencingToken != 1 {
		t.Fatalf("stored fulfillment after conflict = %#v", got)
	}
}

func TestMySQLStoreConcurrentFencingNeverLeavesOlderToken(t *testing.T) {
	store := integrationStore(t)
	first := testCommand("order-1", "shipment-1", "01J4T4SKP8M4V5KX7Y2Q3Z9AAA", 1)
	current := testCommand("order-1", "shipment-1", "01J4T4SKP8M4V5KX7Y2Q3Z9BBB", 2)
	start := make(chan struct{})
	errorsByToken := make(chan error, 2)
	var group sync.WaitGroup
	for _, command := range []Command{first, current} {
		group.Add(1)
		go func(command Command) {
			defer group.Done()
			<-start
			_, err := store.Apply(t.Context(), command)
			errorsByToken <- err
		}(command)
	}
	close(start)
	group.Wait()
	close(errorsByToken)
	for err := range errorsByToken {
		if err != nil && !errors.Is(err, ErrStaleFencing) {
			t.Fatalf("concurrent Apply() error = %v", err)
		}
	}
	if got := readFulfillment(t, store, "order-1"); got.FencingToken != 2 || got.TaskID != current.TaskID {
		t.Fatalf("stored fulfillment after concurrent Apply() = %#v, want current token", got)
	}
}

func testCommand(orderID, fulfillmentRef, taskID string, token uint64) Command {
	return Command{OrderID: orderID, FulfillmentRef: fulfillmentRef, TaskID: taskID, FencingToken: domain.FencingToken(token)}
}
