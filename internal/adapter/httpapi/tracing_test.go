package httpapi

import (
	"bytes"
	"net/http"
	"net/http/httptest"
	"testing"

	"go.opentelemetry.io/otel/trace"

	"github.com/gabrielparanhosdev/insurance-quote-api/internal/observability"
	"github.com/gabrielparanhosdev/insurance-quote-api/internal/testsupport"
)

func TestTracing(t *testing.T) {
	for _, tt := range []struct {
		name     string
		method   string
		path     string
		wantName string
		route    string
		status   int64
	}{
		{name: "names the span after the route", method: http.MethodGet, path: "/quotes/1", wantName: "GET /quotes/{id}", route: "/quotes/{id}", status: http.StatusNotFound},
		{name: "keeps the method alone without a route", method: http.MethodGet, path: "/policies", wantName: "GET", status: http.StatusNotFound},
	} {
		t.Run(tt.name, func(t *testing.T) {
			recorder := testsupport.RecordSpans(t)

			newTestRouter(t).ServeHTTP(httptest.NewRecorder(), httptest.NewRequest(tt.method, tt.path, nil))

			spans := recorder.Ended()
			if len(spans) != 1 || spans[0].Name() != tt.wantName || spans[0].SpanKind() != trace.SpanKindServer {
				t.Fatalf("expected one server span %q, got %v", tt.wantName, spans)
			}
			route, found := testsupport.SpanAttribute(spans[0], "http.route")
			if tt.route != "" && route.AsString() != tt.route || tt.route == "" && found {
				t.Errorf("expected route %q, got %v", tt.route, route)
			}
			if status, _ := testsupport.SpanAttribute(spans[0], "http.response.status_code"); status.AsInt64() != tt.status {
				t.Errorf("expected status %d, got %v", tt.status, status)
			}
		})
	}

	t.Run("leaves probes and scrapes out", func(t *testing.T) {
		recorder := testsupport.RecordSpans(t)
		router := newTestRouter(t)

		for _, path := range []string{"/health", "/ready", "/metrics"} {
			router.ServeHTTP(httptest.NewRecorder(), httptest.NewRequest(http.MethodGet, path, nil))
		}

		if spans := recorder.Ended(); len(spans) != 0 {
			t.Fatalf("expected no spans for probes, got %d", len(spans))
		}
	})

	t.Run("continues the trace of the caller", func(t *testing.T) {
		recorder := testsupport.RecordSpans(t)
		request := httptest.NewRequest(http.MethodGet, "/quotes/22345", nil)
		request.Header.Set("traceparent", "00-4bf92f3577b34da6a3ce929d0e0e4736-00f067aa0ba902b7-01")

		newTestRouter(t).ServeHTTP(httptest.NewRecorder(), request)

		spans := recorder.Ended()
		if len(spans) != 1 || spans[0].SpanContext().TraceID().String() != "4bf92f3577b34da6a3ce929d0e0e4736" || spans[0].Parent().SpanID().String() != "00f067aa0ba902b7" {
			t.Fatalf("expected the span under the caller's trace, got %v", spans)
		}
	})

	t.Run("puts the trace on the log lines of the request", func(t *testing.T) {
		recorder := testsupport.RecordSpans(t)
		var output bytes.Buffer
		router := NewRouter(&fakeCreator{}, &fakeGetter{}, nil, testDocs, observability.NewLogger(&output, "insurance-quote-api"), observability.NewMetrics())

		router.ServeHTTP(httptest.NewRecorder(), httptest.NewRequest(http.MethodGet, "/quotes/1", nil))

		span := recorder.Ended()[0].SpanContext()
		lines := accessLines(t, &output)
		if len(lines) != 1 || lines[0]["trace_id"] != span.TraceID().String() || lines[0]["span_id"] != span.SpanID().String() {
			t.Fatalf("expected trace %s and span %s on the access line, got %v", span.TraceID(), span.SpanID(), lines)
		}
	})
}
