package httpapi

import (
	"bytes"
	"encoding/json"
	"errors"
	"net/http"
	"net/http/httptest"
	"os"
	"regexp"
	"strings"
	"testing"
	"testing/fstest"

	"github.com/gabrielparanhosdev/insurance-quote-api/internal/domain"
	"github.com/gabrielparanhosdev/insurance-quote-api/internal/observability"
	"github.com/gabrielparanhosdev/insurance-quote-api/internal/testsupport"
)

var testDocs = fstest.MapFS{
	"index.html":   {Data: []byte(`<div id="swagger-ui"></div>`)},
	"openapi.yaml": {Data: []byte("openapi: 3.0.3\n")},
}

func newTestRouter(t *testing.T) http.Handler {
	t.Helper()
	quote := loadQuoteRequest(t).toDomain()
	quote.ID = 22345
	getter := &fakeGetter{quotes: map[int64]domain.Quote{22345: quote}}
	return NewRouter(&fakeCreator{}, getter, nil, testDocs, discardLogger(), observability.NewMetrics())
}

var securityHeaders = map[string]string{
	"Cache-Control":           "no-store",
	"Content-Security-Policy": "frame-ancestors 'none'",
	"X-Content-Type-Options":  "nosniff",
}

func TestRouter(t *testing.T) {
	tests := []struct {
		name       string
		method     string
		path       string
		body       []byte
		wantStatus int
	}{
		{name: "health", method: http.MethodGet, path: "/health", wantStatus: http.StatusOK},
		{name: "health rejects post", method: http.MethodPost, path: "/health", wantStatus: http.StatusMethodNotAllowed},
		{name: "ready", method: http.MethodGet, path: "/ready", wantStatus: http.StatusOK},
		{name: "ready rejects post", method: http.MethodPost, path: "/ready", wantStatus: http.StatusMethodNotAllowed},
		{name: "metrics", method: http.MethodGet, path: "/metrics", wantStatus: http.StatusOK},
		{name: "metrics rejects post", method: http.MethodPost, path: "/metrics", wantStatus: http.StatusMethodNotAllowed},
		{name: "create quote", method: http.MethodPost, path: "/quotes", body: readPayload(t), wantStatus: http.StatusCreated},
		{name: "get quote", method: http.MethodGet, path: "/quotes/22345", wantStatus: http.StatusOK},
		{name: "get quote with invalid id", method: http.MethodGet, path: "/quotes/abc", wantStatus: http.StatusBadRequest},
		{name: "list quotes not supported", method: http.MethodGet, path: "/quotes", wantStatus: http.StatusMethodNotAllowed},
		{name: "delete quote not supported", method: http.MethodDelete, path: "/quotes/22345", wantStatus: http.StatusMethodNotAllowed},
		{name: "unknown path", method: http.MethodGet, path: "/policies", wantStatus: http.StatusNotFound},
		{name: "docs page", method: http.MethodGet, path: "/docs/", wantStatus: http.StatusOK},
	}

	router := newTestRouter(t)
	for _, tt := range tests {
		t.Run(tt.name, func(t *testing.T) {
			recorder := httptest.NewRecorder()
			request := httptest.NewRequest(tt.method, tt.path, bytes.NewReader(tt.body))
			if tt.body != nil {
				request.Header.Set("Content-Type", "application/json")
			}

			router.ServeHTTP(recorder, request)

			if recorder.Code != tt.wantStatus {
				t.Fatalf("%s %s = %d, want %d", tt.method, tt.path, recorder.Code, tt.wantStatus)
			}
			for name, want := range securityHeaders {
				if got := recorder.Header().Get(name); got != want {
					t.Errorf("%s %s header %s = %q, want %q", tt.method, tt.path, name, got, want)
				}
			}
		})
	}
}

func TestHealth(t *testing.T) {
	recorder := httptest.NewRecorder()
	newTestRouter(t).ServeHTTP(recorder, httptest.NewRequest(http.MethodGet, "/health", nil))

	if got := recorder.Header().Get("Content-Type"); got != "application/json" {
		t.Fatalf("expected application/json, got %q", got)
	}
	var body map[string]string
	if err := json.Unmarshal(recorder.Body.Bytes(), &body); err != nil {
		t.Fatalf("decode body: %v", err)
	}
	if len(body) != 1 || body["status"] != "ok" {
		t.Fatalf(`expected {"status":"ok"}, got %v`, body)
	}
}

func TestDocsRoutes(t *testing.T) {
	tests := []struct {
		name            string
		path            string
		wantStatus      int
		wantContentType string
		wantBody        string
	}{
		{name: "swagger ui", path: "/docs/", wantStatus: http.StatusOK, wantContentType: "text/html; charset=utf-8", wantBody: "swagger-ui"},
		{name: "openapi contract", path: "/docs/openapi.yaml", wantStatus: http.StatusOK, wantContentType: "application/yaml", wantBody: "openapi: 3.0.3"},
		{name: "docs without trailing slash", path: "/docs", wantStatus: http.StatusTemporaryRedirect},
		{name: "missing file", path: "/docs/secret.txt", wantStatus: http.StatusNotFound},
	}

	router := newTestRouter(t)
	for _, tt := range tests {
		t.Run(tt.name, func(t *testing.T) {
			recorder := httptest.NewRecorder()
			router.ServeHTTP(recorder, httptest.NewRequest(http.MethodGet, tt.path, nil))

			if recorder.Code != tt.wantStatus {
				t.Fatalf("GET %s = %d, want %d", tt.path, recorder.Code, tt.wantStatus)
			}
			if tt.wantContentType != "" && recorder.Header().Get("Content-Type") != tt.wantContentType {
				t.Fatalf("expected %q, got %q", tt.wantContentType, recorder.Header().Get("Content-Type"))
			}
			if !strings.Contains(recorder.Body.String(), tt.wantBody) {
				t.Fatalf("expected body to contain %q, got %q", tt.wantBody, recorder.Body.String())
			}
		})
	}
}

func TestDocsServeProjectFiles(t *testing.T) {
	docs := os.DirFS(testsupport.ProjectPath(t, "api"))
	router := NewRouter(&fakeCreator{}, &fakeGetter{}, nil, docs, discardLogger(), observability.NewMetrics())

	for path, want := range map[string]string{
		"/docs/":             `url: "openapi.yaml"`,
		"/docs/openapi.yaml": "title: Insurance Quote API",
	} {
		recorder := httptest.NewRecorder()
		router.ServeHTTP(recorder, httptest.NewRequest(http.MethodGet, path, nil))

		if recorder.Code != http.StatusOK || !strings.Contains(recorder.Body.String(), want) {
			t.Fatalf("GET %s = %d, expected body with %q", path, recorder.Code, want)
		}
	}
}

func TestDocsPagePinsExternalAssets(t *testing.T) {
	page, err := os.ReadFile(testsupport.ProjectPath(t, "api", "index.html"))
	if err != nil {
		t.Fatalf("read docs page: %v", err)
	}
	external := regexp.MustCompile(`<(?:script|link)\b[^>]*\b(?:src|href)="https://[^"]*"[^>]*>`)

	tags := external.FindAllString(string(page), -1)

	if len(tags) == 0 {
		t.Fatal("expected external assets in the docs page")
	}
	for _, tag := range tags {
		if !regexp.MustCompile(`\bintegrity="sha384-[A-Za-z0-9+/]+={0,2}"`).MatchString(tag) || !strings.Contains(tag, `crossorigin="anonymous"`) {
			t.Errorf("expected sha384 integrity and crossorigin on %s", tag)
		}
	}
}

func TestRequestID(t *testing.T) {
	generated := regexp.MustCompile(`^[A-Z2-7]{26}$`)

	for _, tt := range []struct {
		name     string
		incoming string
		want     string
	}{
		{name: "generated when missing"},
		{name: "kept from the caller", incoming: "gateway-7f3a.1_b", want: "gateway-7f3a.1_b"},
		{name: "kept at 64 characters", incoming: strings.Repeat("a", 64), want: strings.Repeat("a", 64)},
		{name: "replaced when too long", incoming: strings.Repeat("a", 65)},
		{name: "replaced when it could forge a log line", incoming: "abc\n{\"level\":\"ERROR\"}"},
		{name: "replaced when it has spaces", incoming: "abc def"},
	} {
		t.Run(tt.name, func(t *testing.T) {
			recorder := httptest.NewRecorder()
			request := httptest.NewRequest(http.MethodGet, "/health", nil)
			if tt.incoming != "" {
				request.Header.Set("X-Request-ID", tt.incoming)
			}

			newTestRouter(t).ServeHTTP(recorder, request)

			got := recorder.Header().Get("X-Request-ID")
			if tt.want != "" && got != tt.want {
				t.Fatalf("expected request id %q, got %q", tt.want, got)
			}
			if tt.want == "" && !generated.MatchString(got) {
				t.Fatalf("expected a generated request id, got %q", got)
			}
		})
	}

	t.Run("is a new one for every request", func(t *testing.T) {
		router := newTestRouter(t)
		first, second := httptest.NewRecorder(), httptest.NewRecorder()
		router.ServeHTTP(first, httptest.NewRequest(http.MethodGet, "/health", nil))
		router.ServeHTTP(second, httptest.NewRequest(http.MethodGet, "/health", nil))

		if first.Header().Get("X-Request-ID") == second.Header().Get("X-Request-ID") {
			t.Fatalf("expected different request ids, got %q twice", first.Header().Get("X-Request-ID"))
		}
	})

	t.Run("goes on the log lines of the request", func(t *testing.T) {
		var output bytes.Buffer
		logger := observability.NewLogger(&output, "insurance-quote-api")
		getter := &fakeGetter{err: errors.New("find quote 1: connection refused")}
		router := NewRouter(&fakeCreator{}, getter, nil, testDocs, logger, observability.NewMetrics())
		recorder := httptest.NewRecorder()
		request := httptest.NewRequest(http.MethodGet, "/quotes/1", nil)
		request.Header.Set("X-Request-ID", "req-123")

		router.ServeHTTP(recorder, request)

		lines := logLines(t, &output)
		if len(lines) != 2 || lines[0]["msgid"] != "quote.get_failed" || lines[0]["level"] != "error" || lines[1]["msgid"] != "http.request" {
			t.Fatalf("expected the failure and then the access line, got %v", lines)
		}
		for _, line := range lines {
			if line["request_id"] != "req-123" {
				t.Fatalf("expected request id req-123 on every line, got %v", line)
			}
		}
	})
}
