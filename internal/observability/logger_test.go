package observability_test

import (
	"bytes"
	"context"
	"encoding/json"
	"log/slog"
	"os"
	"regexp"
	"strconv"
	"testing"
	"time"

	"go.opentelemetry.io/otel/trace"

	"github.com/gabrielparanhosdev/insurance-quote-api/internal/observability"
)

func logLine(t *testing.T, ctx context.Context, write func(*slog.Logger)) map[string]any {
	t.Helper()
	var output bytes.Buffer
	write(observability.NewLogger(&output, "insurance-quote-api"))

	var line map[string]any
	if err := json.Unmarshal(output.Bytes(), &line); err != nil {
		t.Fatalf("decode log line %q: %v", output.String(), err)
	}
	return line
}

func TestLoggerHeader(t *testing.T) {
	line := logLine(t, context.Background(), func(logger *slog.Logger) {
		logger.Info("policy attached", observability.MsgID("policy.attached"), "quote_id", 8)
	})
	hostname, _ := os.Hostname()

	want := map[string]any{
		"hostname": hostname,
		"app_name": "insurance-quote-api",
		"procid":   strconv.Itoa(os.Getpid()),
		"msgid":    "policy.attached",
		"msg":      "policy attached",
		"quote_id": float64(8),
	}
	for key, value := range want {
		if line[key] != value {
			t.Errorf("expected %s = %v, got %v", key, value, line[key])
		}
	}
	timestamp, _ := line["timestamp"].(string)
	if !regexp.MustCompile(`^\d{4}-\d{2}-\d{2}T\d{2}:\d{2}:\d{2}\.\d{6}(Z|[+-]\d{2}:\d{2})$`).MatchString(timestamp) {
		t.Errorf("expected an RFC 3339 timestamp with microseconds, got %q", timestamp)
	}
	if _, ok := line["time"]; ok {
		t.Errorf("expected time renamed to timestamp, got %v", line)
	}
}

func TestLoggerSeverity(t *testing.T) {
	for _, tt := range []struct {
		level    slog.Level
		severity float64
		name     string
	}{
		{level: observability.LevelEmergency + 4, severity: 0, name: "emergency"},
		{level: observability.LevelEmergency, severity: 0, name: "emergency"},
		{level: observability.LevelAlert, severity: 1, name: "alert"},
		{level: observability.LevelCritical, severity: 2, name: "critical"},
		{level: observability.LevelError, severity: 3, name: "error"},
		{level: observability.LevelCritical - 1, severity: 3, name: "error"},
		{level: observability.LevelWarning, severity: 4, name: "warning"},
		{level: observability.LevelNotice, severity: 5, name: "notice"},
		{level: observability.LevelInformational, severity: 6, name: "informational"},
		{level: observability.LevelNotice - 1, severity: 6, name: "informational"},
		{level: observability.LevelDebug, severity: 7, name: "debug"},
	} {
		t.Run(tt.name+" at "+tt.level.String(), func(t *testing.T) {
			line := logLine(t, context.Background(), func(logger *slog.Logger) {
				logger.Handler().Handle(context.Background(), slog.NewRecord(time.Now(), tt.level, "event", 0))
			})

			if line["severity"] != tt.severity || line["level"] != tt.name {
				t.Fatalf("expected severity %v %q, got %v %v", tt.severity, tt.name, line["severity"], line["level"])
			}
		})
	}
}

func TestLoggerKeepsAttributesNamedLikeTheHeader(t *testing.T) {
	line := logLine(t, context.Background(), func(logger *slog.Logger) {
		logger.Info("event", "time", "1s", "level", "high", "min_level", observability.LevelWarning, slog.Group("retry", slog.Time("time", time.Date(2026, 12, 8, 10, 0, 0, 0, time.UTC))))
	})

	retry, _ := line["retry"].(map[string]any)
	if line["time"] != "1s" || line["level"] != "high" || line["min_level"] != "WARN" || retry["time"] != "2026-12-08T10:00:00Z" {
		t.Fatalf("expected grouped attributes untouched, got %v", line)
	}
}

func TestLoggerRequestID(t *testing.T) {
	ctx := observability.WithRequestID(context.Background(), "req-123")

	t.Run("adds the request id from the context", func(t *testing.T) {
		line := logLine(t, ctx, func(logger *slog.Logger) { logger.InfoContext(ctx, "quote created") })

		if line["request_id"] != "req-123" {
			t.Fatalf("expected the request id on the line, got %v", line)
		}
	})

	t.Run("leaves the line alone without a request id", func(t *testing.T) {
		line := logLine(t, ctx, func(logger *slog.Logger) { logger.Info("quote created") })

		if _, ok := line["request_id"]; ok {
			t.Fatalf("expected no request id, got %v", line)
		}
	})

	t.Run("keeps adding it after With", func(t *testing.T) {
		line := logLine(t, ctx, func(logger *slog.Logger) { logger.With("component", "http").InfoContext(ctx, "quote created") })

		if line["request_id"] != "req-123" || line["component"] != "http" || line["severity"] != float64(6) {
			t.Fatalf("expected the request id next to the attribute, got %v", line)
		}
	})

	t.Run("keeps adding it inside a group", func(t *testing.T) {
		line := logLine(t, ctx, func(logger *slog.Logger) { logger.WithGroup("quote").InfoContext(ctx, "quote created") })

		group, _ := line["quote"].(map[string]any)
		if group["request_id"] != "req-123" {
			t.Fatalf("expected the request id in the group, got %v", line)
		}
	})
}

func TestLoggerTraceContext(t *testing.T) {
	traceID, _ := trace.TraceIDFromHex("4bf92f3577b34da6a3ce929d0e0e4736")
	spanID, _ := trace.SpanIDFromHex("00f067aa0ba902b7")
	ctx := trace.ContextWithSpanContext(context.Background(), trace.NewSpanContext(trace.SpanContextConfig{
		TraceID:    traceID,
		SpanID:     spanID,
		TraceFlags: trace.FlagsSampled,
	}))

	t.Run("adds the trace and span ids from the context", func(t *testing.T) {
		line := logLine(t, ctx, func(logger *slog.Logger) { logger.InfoContext(ctx, "quote created") })

		if line["trace_id"] != "4bf92f3577b34da6a3ce929d0e0e4736" || line["span_id"] != "00f067aa0ba902b7" {
			t.Fatalf("expected the trace and span ids on the line, got %v", line)
		}
	})

	t.Run("leaves the line alone without a span", func(t *testing.T) {
		line := logLine(t, ctx, func(logger *slog.Logger) { logger.Info("quote created") })

		if _, ok := line["trace_id"]; ok {
			t.Fatalf("expected no trace id, got %v", line)
		}
		if _, ok := line["span_id"]; ok {
			t.Fatalf("expected no span id, got %v", line)
		}
	})
}
