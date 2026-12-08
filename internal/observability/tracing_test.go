package observability_test

import (
	"bytes"
	"context"
	"encoding/json"
	"errors"
	"log/slog"
	"slices"
	"strings"
	"testing"

	"go.opentelemetry.io/otel"

	"github.com/gabrielparanhosdev/insurance-quote-api/internal/observability"
	"github.com/gabrielparanhosdev/insurance-quote-api/internal/testsupport"
)

func keepGlobals(t *testing.T) {
	t.Helper()
	provider, propagator, handler := otel.GetTracerProvider(), otel.GetTextMapPropagator(), otel.GetErrorHandler()
	t.Cleanup(func() {
		otel.SetTracerProvider(provider)
		otel.SetTextMapPropagator(propagator)
		otel.SetErrorHandler(handler)
	})
}

func traceOnce(t *testing.T) []testsupport.Span {
	t.Helper()
	keepGlobals(t)
	collector := testsupport.StartCollector(t)
	t.Setenv("OTEL_EXPORTER_OTLP_ENDPOINT", collector.URL)
	ctx := context.Background()

	shutdown, err := observability.SetupTracing(ctx, "insurance-quote-api", slog.New(slog.DiscardHandler))
	if err != nil {
		t.Fatalf("setup tracing: %v", err)
	}
	_, span := otel.Tracer("test").Start(ctx, "create quote")
	span.End()
	if err := shutdown(ctx); err != nil {
		t.Fatalf("shutdown tracing: %v", err)
	}
	return collector.Spans()
}

func TestSetupTracing(t *testing.T) {
	t.Run("exports spans over otlp named after the service", func(t *testing.T) {
		spans := traceOnce(t)

		if len(spans) != 1 || spans[0].Name != "create quote" || spans[0].Service != "insurance-quote-api" {
			t.Fatalf("expected one create quote span from insurance-quote-api, got %+v", spans)
		}
	})

	t.Run("lets OTEL_SERVICE_NAME rename the service", func(t *testing.T) {
		t.Setenv("OTEL_SERVICE_NAME", "quotes-canary")

		spans := traceOnce(t)

		if len(spans) != 1 || spans[0].Service != "quotes-canary" {
			t.Fatalf("expected the span from quotes-canary, got %+v", spans)
		}
	})

	t.Run("propagates w3c trace context and baggage", func(t *testing.T) {
		keepGlobals(t)
		t.Setenv("OTEL_TRACES_EXPORTER", "none")

		shutdown, err := observability.SetupTracing(context.Background(), "insurance-quote-api", slog.New(slog.DiscardHandler))
		if err != nil {
			t.Fatalf("setup tracing: %v", err)
		}
		defer shutdown(context.Background())

		fields := otel.GetTextMapPropagator().Fields()
		slices.Sort(fields)
		if want := []string{"baggage", "traceparent", "tracestate"}; !slices.Equal(fields, want) {
			t.Fatalf("expected %v, got %v", want, fields)
		}
	})

	t.Run("logs tracing errors through the application logger", func(t *testing.T) {
		keepGlobals(t)
		t.Setenv("OTEL_TRACES_EXPORTER", "none")
		var output bytes.Buffer

		shutdown, err := observability.SetupTracing(context.Background(), "insurance-quote-api", observability.NewLogger(&output, "insurance-quote-api"))
		if err != nil {
			t.Fatalf("setup tracing: %v", err)
		}
		defer shutdown(context.Background())
		otel.Handle(errors.New("traces export: connection refused"))

		var line map[string]any
		if err := json.Unmarshal(output.Bytes(), &line); err != nil {
			t.Fatalf("expected one json log line, got %q", output.String())
		}
		if line["msgid"] != "tracing.failed" || line["level"] != "warning" || line["error"] != "traces export: connection refused" {
			t.Fatalf("expected a tracing.failed warning, got %v", line)
		}
	})

	t.Run("still traces with ids when export is off", func(t *testing.T) {
		keepGlobals(t)
		t.Setenv("OTEL_TRACES_EXPORTER", "none")

		shutdown, err := observability.SetupTracing(context.Background(), "insurance-quote-api", slog.New(slog.DiscardHandler))
		if err != nil {
			t.Fatalf("setup tracing: %v", err)
		}
		defer shutdown(context.Background())
		_, span := otel.Tracer("test").Start(context.Background(), "create quote")
		defer span.End()

		if !span.SpanContext().IsValid() || !span.SpanContext().IsSampled() {
			t.Fatalf("expected a sampled span with ids, got %+v", span.SpanContext())
		}
	})

	for _, tc := range []struct {
		name  string
		key   string
		value string
		want  string
	}{
		{name: "an unknown exporter", key: "OTEL_TRACES_EXPORTER", value: "carrier-pigeon", want: "span exporter"},
		{name: "malformed resource attributes", key: "OTEL_RESOURCE_ATTRIBUTES", value: "team", want: "resource"},
	} {
		t.Run("fails on "+tc.name, func(t *testing.T) {
			keepGlobals(t)
			t.Setenv(tc.key, tc.value)

			_, err := observability.SetupTracing(context.Background(), "insurance-quote-api", slog.New(slog.DiscardHandler))

			if err == nil || !strings.Contains(err.Error(), tc.want) {
				t.Fatalf("expected a %s error, got %v", tc.want, err)
			}
		})
	}
}
