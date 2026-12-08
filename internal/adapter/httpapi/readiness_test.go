package httpapi

import (
	"bytes"
	"context"
	"encoding/json"
	"errors"
	"maps"
	"net/http"
	"net/http/httptest"
	"testing"
	"testing/synctest"
	"time"

	"github.com/gabrielparanhosdev/insurance-quote-api/internal/observability"
)

func up(context.Context) error { return nil }

func down(context.Context) error { return errors.New("dial tcp 127.0.0.1:5432: connection refused") }

func serveReady(t *testing.T, checks map[string]ReadinessCheck) (*httptest.ResponseRecorder, *bytes.Buffer) {
	t.Helper()
	var output bytes.Buffer
	router := NewRouter(&fakeCreator{}, &fakeGetter{}, checks, testDocs, observability.NewLogger(&output, "insurance-quote-api"), observability.NewMetrics())
	request := httptest.NewRequest(http.MethodGet, "/ready", nil)
	request.Header.Set("X-Request-ID", "req-ready")
	recorder := httptest.NewRecorder()

	router.ServeHTTP(recorder, request)

	return recorder, &output
}

func TestReadiness(t *testing.T) {
	for _, tt := range []struct {
		name       string
		checks     map[string]ReadinessCheck
		wantStatus int
		wantBody   readinessResponse
	}{
		{
			name:       "ready without checks",
			wantStatus: http.StatusOK,
			wantBody:   readinessResponse{Status: "ready", Checks: map[string]string{}},
		},
		{
			name:       "ready when every check passes",
			checks:     map[string]ReadinessCheck{"database": up, "consumer": up},
			wantStatus: http.StatusOK,
			wantBody:   readinessResponse{Status: "ready", Checks: map[string]string{"database": "up", "consumer": "up"}},
		},
		{
			name:       "not ready when one check fails",
			checks:     map[string]ReadinessCheck{"database": down, "consumer": up},
			wantStatus: http.StatusServiceUnavailable,
			wantBody:   readinessResponse{Status: "not_ready", Checks: map[string]string{"database": "down", "consumer": "up"}},
		},
	} {
		t.Run(tt.name, func(t *testing.T) {
			recorder, _ := serveReady(t, tt.checks)

			if recorder.Code != tt.wantStatus {
				t.Fatalf("expected status %d, got %d", tt.wantStatus, recorder.Code)
			}
			if got := recorder.Header().Get("Content-Type"); got != "application/json" {
				t.Fatalf("expected application/json, got %q", got)
			}
			var body readinessResponse
			if err := json.Unmarshal(recorder.Body.Bytes(), &body); err != nil {
				t.Fatalf("decode body: %v", err)
			}
			if body.Status != tt.wantBody.Status || !maps.Equal(body.Checks, tt.wantBody.Checks) {
				t.Fatalf("expected %+v, got %+v", tt.wantBody, body)
			}
		})
	}

	t.Run("logs the failed check without putting the cause in the response", func(t *testing.T) {
		recorder, output := serveReady(t, map[string]ReadinessCheck{"database": down, "consumer": up})

		var failures []map[string]any
		for _, line := range logLines(t, output) {
			if line["msgid"] == "readiness.check_failed" {
				failures = append(failures, line)
			}
		}
		want := map[string]any{"level": "warning", "check": "database", "error": "dial tcp 127.0.0.1:5432: connection refused", "request_id": "req-ready"}
		if len(failures) != 1 {
			t.Fatalf("expected one failed check logged, got %v", failures)
		}
		for key, value := range want {
			if failures[0][key] != value {
				t.Errorf("expected %s = %v, got %v", key, value, failures[0][key])
			}
		}
		if bytes.Contains(recorder.Body.Bytes(), []byte("connection refused")) {
			t.Fatalf("expected the cause kept out of the response, got %s", recorder.Body)
		}
	})

	t.Run("gives the checks two seconds", func(t *testing.T) {
		synctest.Test(t, func(t *testing.T) {
			var left time.Duration
			serveReady(t, map[string]ReadinessCheck{"database": func(ctx context.Context) error {
				deadline, _ := ctx.Deadline()
				left = time.Until(deadline)
				return nil
			}})

			if left != 2*time.Second {
				t.Fatalf("expected a 2s deadline, got %s", left)
			}
		})
	})
}
