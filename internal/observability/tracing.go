package observability

import (
	"context"
	"fmt"
	"strings"

	"go.opentelemetry.io/otel"
	"go.opentelemetry.io/otel/exporters/otlp/otlptrace/otlptracegrpc"
	"go.opentelemetry.io/otel/propagation"
	"go.opentelemetry.io/otel/sdk/resource"
	sdktrace "go.opentelemetry.io/otel/sdk/trace"
	"go.opentelemetry.io/otel/semconv/v1.26.0"
	"go.opentelemetry.io/otel/trace"
	"google.golang.org/grpc/metadata"
)

// ConfigureTracing installs W3C propagation. An empty endpoint keeps the
// default no-op provider; a non-empty endpoint enables OTLP/gRPC export.
func ConfigureTracing(ctx context.Context, serviceName, endpoint string) (func(context.Context) error, error) {
	otel.SetTextMapPropagator(propagation.TraceContext{})
	if strings.TrimSpace(endpoint) == "" {
		return func(context.Context) error { return nil }, nil
	}
	exporter, err := otlptracegrpc.New(ctx, otlptracegrpc.WithEndpoint(endpoint), otlptracegrpc.WithInsecure())
	if err != nil {
		return nil, fmt.Errorf("create OTLP trace exporter: %w", err)
	}
	provider := sdktrace.NewTracerProvider(
		sdktrace.WithBatcher(exporter),
		sdktrace.WithResource(resource.NewWithAttributes("", semconv.ServiceName(serviceName))),
	)
	otel.SetTracerProvider(provider)
	return provider.Shutdown, nil
}

// ContextWithTraceHeaders reconstructs a W3C trace context stored with a task.
func ContextWithTraceHeaders(ctx context.Context, traceParent, traceState string) context.Context {
	return otel.GetTextMapPropagator().Extract(ctx, traceHeaders{"traceparent": traceParent, "tracestate": traceState})
}

// TraceHeaders returns W3C context values suitable for task persistence.
func TraceHeaders(ctx context.Context) (string, string) {
	carrier := traceHeaders{}
	otel.GetTextMapPropagator().Inject(ctx, carrier)
	return carrier["traceparent"], carrier["tracestate"]
}

// ContextWithIncomingGRPCTrace extracts W3C headers from gRPC metadata.
func ContextWithIncomingGRPCTrace(ctx context.Context) context.Context {
	values, ok := metadata.FromIncomingContext(ctx)
	if !ok {
		return ctx
	}
	return otel.GetTextMapPropagator().Extract(ctx, metadataCarrier(values))
}

// ContextWithOutgoingGRPCTrace injects W3C headers into copied gRPC metadata.
func ContextWithOutgoingGRPCTrace(ctx context.Context) context.Context {
	values, _ := metadata.FromOutgoingContext(ctx)
	values = values.Copy()
	otel.GetTextMapPropagator().Inject(ctx, metadataCarrier(values))
	return metadata.NewOutgoingContext(ctx, values)
}

// Start starts a named span through the currently configured provider.
func Start(ctx context.Context, name string, options ...trace.SpanStartOption) (context.Context, trace.Span) {
	return otel.Tracer("task-platform").Start(ctx, name, options...)
}

type traceHeaders map[string]string

func (h traceHeaders) Get(key string) string { return h[strings.ToLower(key)] }
func (h traceHeaders) Set(key, value string) { h[strings.ToLower(key)] = value }
func (h traceHeaders) Keys() []string        { return []string{"traceparent", "tracestate"} }

type metadataCarrier metadata.MD

func (c metadataCarrier) Get(key string) string {
	values := metadata.MD(c).Get(key)
	if len(values) == 0 {
		return ""
	}
	return values[0]
}

func (c metadataCarrier) Set(key, value string) { metadata.MD(c).Set(key, value) }
func (c metadataCarrier) Keys() []string {
	keys := make([]string, 0, len(c))
	for key := range c {
		keys = append(keys, key)
	}
	return keys
}
