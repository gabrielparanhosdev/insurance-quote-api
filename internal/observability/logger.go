package observability

import (
	"cmp"
	"context"
	"io"
	"log/slog"
	"os"
	"strconv"

	"go.opentelemetry.io/otel/trace"
)

const (
	LevelDebug         = slog.LevelDebug
	LevelInformational = slog.LevelInfo
	LevelNotice        = slog.Level(2)
	LevelWarning       = slog.LevelWarn
	LevelError         = slog.LevelError
	LevelCritical      = slog.Level(12)
	LevelAlert         = slog.Level(16)
	LevelEmergency     = slog.Level(20)
)

const (
	timestampLayout = "2006-01-02T15:04:05.000000Z07:00"
	nilValue        = "-"
	debugSeverity   = 7
	debugName       = "debug"
)

var severities = []struct {
	level slog.Level
	code  int
	name  string
}{
	{level: LevelEmergency, code: 0, name: "emergency"},
	{level: LevelAlert, code: 1, name: "alert"},
	{level: LevelCritical, code: 2, name: "critical"},
	{level: LevelError, code: 3, name: "error"},
	{level: LevelWarning, code: 4, name: "warning"},
	{level: LevelNotice, code: 5, name: "notice"},
	{level: LevelInformational, code: 6, name: "informational"},
}

func NewLogger(w io.Writer, appName string) *slog.Logger {
	handler := slog.NewJSONHandler(w, &slog.HandlerOptions{ReplaceAttr: rfc5424})
	return slog.New(contextHandler{Handler: handler.WithAttrs([]slog.Attr{
		slog.String("hostname", hostname()),
		slog.String("app_name", appName),
		slog.String("procid", strconv.Itoa(os.Getpid())),
	})})
}

func MsgID(id string) slog.Attr {
	return slog.String("msgid", id)
}

func severity(level slog.Level) (int, string) {
	for _, s := range severities {
		if level >= s.level {
			return s.code, s.name
		}
	}
	return debugSeverity, debugName
}

func rfc5424(groups []string, attr slog.Attr) slog.Attr {
	if len(groups) > 0 {
		return attr
	}
	if attr.Key == slog.TimeKey && attr.Value.Kind() == slog.KindTime {
		return slog.String("timestamp", attr.Value.Time().Format(timestampLayout))
	}
	if level, ok := attr.Value.Any().(slog.Level); ok && attr.Key == slog.LevelKey {
		_, name := severity(level)
		return slog.String(slog.LevelKey, name)
	}
	return attr
}

func hostname() string {
	name, _ := os.Hostname()
	return cmp.Or(name, nilValue)
}

type contextHandler struct {
	slog.Handler
}

func (h contextHandler) Handle(ctx context.Context, record slog.Record) error {
	code, _ := severity(record.Level)
	record.AddAttrs(slog.Int("severity", code))
	if id := RequestID(ctx); id != "" {
		record.AddAttrs(slog.String("request_id", id))
	}
	if span := trace.SpanContextFromContext(ctx); span.IsValid() {
		record.AddAttrs(slog.String("trace_id", span.TraceID().String()), slog.String("span_id", span.SpanID().String()))
	}
	return h.Handler.Handle(ctx, record)
}

func (h contextHandler) WithAttrs(attrs []slog.Attr) slog.Handler {
	return contextHandler{Handler: h.Handler.WithAttrs(attrs)}
}

func (h contextHandler) WithGroup(name string) slog.Handler {
	return contextHandler{Handler: h.Handler.WithGroup(name)}
}
