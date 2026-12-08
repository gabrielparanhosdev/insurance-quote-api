package httpapi

import (
	"bufio"
	"bytes"
	"encoding/json"
	"net/http"
	"net/http/httptest"
	"testing"
	"testing/synctest"
	"time"

	"github.com/gabrielparanhosdev/insurance-quote-api/internal/domain"
	"github.com/gabrielparanhosdev/insurance-quote-api/internal/observability"
)

func logLines(t *testing.T, output *bytes.Buffer) []map[string]any {
	t.Helper()
	var lines []map[string]any
	scanner := bufio.NewScanner(output)
	for scanner.Scan() {
		var line map[string]any
		if err := json.Unmarshal(scanner.Bytes(), &line); err != nil {
			t.Fatalf("decode log line %q: %v", scanner.Text(), err)
		}
		lines = append(lines, line)
	}
	return lines
}

func accessLines(t *testing.T, output *bytes.Buffer) []map[string]any {
	t.Helper()
	var access []map[string]any
	for _, line := range logLines(t, output) {
		if line["msgid"] == "http.request" {
			access = append(access, line)
		}
	}
	return access
}

func TestAccessLog(t *testing.T) {
	quote := loadQuoteRequest(t).toDomain()
	quote.ID = 22345

	for _, tt := range []struct {
		name   string
		method string
		path   string
		body   []byte
		route  string
		status float64
	}{
		{name: "get quote", method: http.MethodGet, path: "/quotes/22345", route: "/quotes/{id}", status: http.StatusOK},
		{name: "create quote", method: http.MethodPost, path: "/quotes", body: readPayload(t), route: "/quotes", status: http.StatusCreated},
		{name: "invalid id", method: http.MethodGet, path: "/quotes/abc", route: "/quotes/{id}", status: http.StatusBadRequest},
		{name: "docs", method: http.MethodGet, path: "/docs/openapi.yaml", route: "/docs/", status: http.StatusOK},
		{name: "unknown path", method: http.MethodGet, path: "/policies", route: "", status: http.StatusNotFound},
		{name: "method not allowed", method: http.MethodDelete, path: "/quotes/22345", route: "", status: http.StatusMethodNotAllowed},
	} {
		t.Run(tt.name, func(t *testing.T) {
			var output bytes.Buffer
			getter := &fakeGetter{quotes: map[int64]domain.Quote{22345: quote}}
			router := NewRouter(&fakeCreator{}, getter, nil, testDocs, observability.NewLogger(&output, "insurance-quote-api"), observability.NewMetrics())
			request := httptest.NewRequest(tt.method, tt.path, bytes.NewReader(tt.body))
			request.Header.Set("Content-Type", "application/json")

			router.ServeHTTP(httptest.NewRecorder(), request)

			lines := accessLines(t, &output)
			if len(lines) != 1 {
				t.Fatalf("expected one access line, got %v", lines)
			}
			want := map[string]any{"level": "informational", "method": tt.method, "route": tt.route, "path": tt.path, "status": tt.status}
			for key, value := range want {
				if lines[0][key] != value {
					t.Errorf("expected %s = %v, got %v", key, value, lines[0][key])
				}
			}
			if _, ok := lines[0]["duration_ms"].(float64); !ok {
				t.Errorf("expected a duration in milliseconds, got %v", lines[0])
			}
		})
	}

	for _, probe := range []string{"/health", "/ready", "/metrics"} {
		t.Run("leaves "+probe+" out at the default level", func(t *testing.T) {
			var output bytes.Buffer
			router := NewRouter(&fakeCreator{}, &fakeGetter{}, nil, testDocs, observability.NewLogger(&output, "insurance-quote-api"), observability.NewMetrics())

			router.ServeHTTP(httptest.NewRecorder(), httptest.NewRequest(http.MethodGet, probe, nil))

			if output.Len() != 0 {
				t.Fatalf("expected no log line for %s, got %q", probe, output.String())
			}
		})
	}
}

func serveLogged(t *testing.T, handler http.HandlerFunc) (*httptest.ResponseRecorder, map[string]any) {
	t.Helper()
	var output bytes.Buffer
	recorder := httptest.NewRecorder()
	withAccessLog(observability.NewLogger(&output, "insurance-quote-api"), handler).ServeHTTP(recorder, httptest.NewRequest(http.MethodGet, "/anything", nil))
	lines := accessLines(t, &output)
	if len(lines) != 1 {
		t.Fatalf("expected one access line, got %v", lines)
	}
	return recorder, lines[0]
}

func TestStatusRecorder(t *testing.T) {
	t.Run("a body without a status is a 200", func(t *testing.T) {
		_, line := serveLogged(t, func(w http.ResponseWriter, _ *http.Request) { _, _ = w.Write([]byte("ok")) })

		if line["status"] != float64(http.StatusOK) {
			t.Fatalf("expected status 200, got %v", line["status"])
		}
	})

	t.Run("no response at all is a 200", func(t *testing.T) {
		_, line := serveLogged(t, func(http.ResponseWriter, *http.Request) {})

		if line["status"] != float64(http.StatusOK) {
			t.Fatalf("expected status 200, got %v", line["status"])
		}
	})

	t.Run("keeps the status that was sent", func(t *testing.T) {
		_, line := serveLogged(t, func(w http.ResponseWriter, _ *http.Request) {
			w.WriteHeader(http.StatusAccepted)
			w.WriteHeader(http.StatusTeapot)
			_, _ = w.Write([]byte("ok"))
		})

		if line["status"] != float64(http.StatusAccepted) {
			t.Fatalf("expected status 202, got %v", line["status"])
		}
	})

	t.Run("ignores a status sent after the body", func(t *testing.T) {
		_, line := serveLogged(t, func(w http.ResponseWriter, _ *http.Request) {
			_, _ = w.Write([]byte("ok"))
			w.WriteHeader(http.StatusInternalServerError)
		})

		if line["status"] != float64(http.StatusOK) {
			t.Fatalf("expected status 200, got %v", line["status"])
		}
	})

	t.Run("still lets the handler flush", func(t *testing.T) {
		recorder, _ := serveLogged(t, func(w http.ResponseWriter, _ *http.Request) {
			if err := http.NewResponseController(w).Flush(); err != nil {
				t.Errorf("flush: %v", err)
			}
		})

		if !recorder.Flushed {
			t.Fatal("expected the response flushed through the recorder")
		}
	})

	t.Run("measures the duration in milliseconds", func(t *testing.T) {
		synctest.Test(t, func(t *testing.T) {
			_, line := serveLogged(t, func(http.ResponseWriter, *http.Request) { time.Sleep(1500 * time.Microsecond) })

			if line["duration_ms"] != 1.5 {
				t.Fatalf("expected 1.5 ms, got %v", line["duration_ms"])
			}
		})
	})
}
