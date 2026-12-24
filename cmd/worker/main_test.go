package main

import (
	"context"
	"testing"

	"task-platform/internal/config"
	"task-platform/internal/domain"
	"task-platform/internal/example/fulfillment"
)

func TestRegisterHandlersWithoutFulfillmentDSN(t *testing.T) {
	handlers, closeHandlers, err := registerHandlers(t.Context(), config.Config{})
	if err != nil {
		t.Fatalf("registerHandlers() error = %v", err)
	}
	t.Cleanup(closeHandlers)
	if handlers["echo"] == nil {
		t.Fatal("echo Handler is not registered")
	}
	if handlers["debug.sleep.v1"] == nil {
		t.Fatal("debug.sleep.v1 Handler is not registered")
	}
	if handlers["order.fulfill.v1"] != nil {
		t.Fatal("fulfillment Handler is registered without a fulfillment DSN")
	}
}

func TestRegisterHandlersWithFulfillmentDSN(t *testing.T) {
	opened := false
	closed := false
	handlers, closeHandlers, err := registerHandlersWith(t.Context(), config.Config{FulfillmentMySQLDSN: "business-dsn"}, func(ctx context.Context, dsn string) (fulfillment.Store, func(), error) {
		opened = true
		if dsn != "business-dsn" || ctx != t.Context() {
			t.Fatalf("open fulfillment store received dsn %q and context %p", dsn, ctx)
		}
		return testFulfillmentStore{}, func() { closed = true }, nil
	})
	if err != nil {
		t.Fatalf("registerHandlersWith() error = %v", err)
	}
	if !opened || handlers["echo"] == nil || handlers["debug.sleep.v1"] == nil || handlers["order.fulfill.v1"] == nil {
		t.Fatalf("handlers = %#v, opened = %t", handlers, opened)
	}
	closeHandlers()
	if !closed {
		t.Fatal("fulfillment cleanup was not called")
	}
}

type testFulfillmentStore struct{}

func (testFulfillmentStore) Apply(context.Context, fulfillment.Command) (fulfillment.Outcome, error) {
	return fulfillment.Outcome{OrderID: "order-1", Status: "fulfilled", FencingToken: domain.FencingToken(1)}, nil
}
