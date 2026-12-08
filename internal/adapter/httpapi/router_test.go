package httpapi

import (
	"bytes"
	"encoding/json"
	"net/http"
	"net/http/httptest"
	"os"
	"regexp"
	"strings"
	"testing"
	"testing/fstest"

	"github.com/gabrielparanhosdev/insurance-quote-api/internal/domain"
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
	return NewRouter(&fakeCreator{}, getter, testDocs, discardLogger())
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
	router := NewRouter(&fakeCreator{}, &fakeGetter{}, docs, discardLogger())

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
