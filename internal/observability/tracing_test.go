package observability

import (
	"context"
	"testing"

	"go.opentelemetry.io/otel"
	"go.opentelemetry.io/otel/trace"
	"google.golang.org/grpc/metadata"
)

func TestTraceHeadersRoundTripThroughStoredAndGRPCContext(t *testing.T) {
	_, err := ConfigureTracing(t.Context(), "test", "")
	if err != nil {
		t.Fatal(err)
	}
	traceID, err := trace.TraceIDFromHex("4bf92f3577b34da6a3ce929d0e0e4736")
	if err != nil {
		t.Fatal(err)
	}
	spanID, err := trace.SpanIDFromHex("00f067aa0ba902b7")
	if err != nil {
		t.Fatal(err)
	}
	ctx := trace.ContextWithSpanContext(context.Background(), trace.NewSpanContext(trace.SpanContextConfig{TraceID: traceID, SpanID: spanID, TraceFlags: trace.FlagsSampled}))
	parent, state := TraceHeaders(ctx)
	if parent == "" {
		t.Fatal("TraceHeaders() did not inject traceparent")
	}
	restored := ContextWithTraceHeaders(context.Background(), parent, state)
	if got := trace.SpanContextFromContext(restored).TraceID(); got != traceID {
		t.Fatalf("stored context trace ID = %s, want %s", got, traceID)
	}
	outgoing := ContextWithOutgoingGRPCTrace(ctx)
	md, _ := metadata.FromOutgoingContext(outgoing)
	incoming := metadata.NewIncomingContext(context.Background(), md)
	if got := trace.SpanContextFromContext(ContextWithIncomingGRPCTrace(incoming)).TraceID(); got != traceID {
		t.Fatalf("gRPC context trace ID = %s, want %s", got, traceID)
	}
	if otel.GetTextMapPropagator() == nil {
		t.Fatal("W3C propagator is required")
	}
}
