package httpapi

import (
	"bytes"
	"net/http"
	"net/http/httptest"
	"strings"
	"testing"
	"testing/synctest"
	"time"

	"github.com/gabrielparanhosdev/insurance-quote-api/internal/domain"
	"github.com/gabrielparanhosdev/insurance-quote-api/internal/observability"
)

func scrapeRouter(t *testing.T, router http.Handler) string {
	t.Helper()
	recorder := httptest.NewRecorder()
	router.ServeHTTP(recorder, httptest.NewRequest(http.MethodGet, "/metrics", nil))
	if recorder.Code != http.StatusOK || !strings.HasPrefix(recorder.Header().Get("Content-Type"), "text/plain") {
		t.Fatalf("expected the text exposition, got %d %q", recorder.Code, recorder.Header().Get("Content-Type"))
	}
	return recorder.Body.String()
}

func TestRequestMetrics(t *testing.T) {
	quote := loadQuoteRequest(t).toDomain()
	quote.ID = 22345
	getter := &fakeGetter{quotes: map[int64]domain.Quote{22345: quote}}
	router := NewRouter(&fakeCreator{}, getter, nil, testDocs, discardLogger(), observability.NewMetrics())

	for _, request := range []*http.Request{
		httptest.NewRequest(http.MethodGet, "/quotes/22345", nil),
		httptest.NewRequest(http.MethodGet, "/quotes/1", nil),
		httptest.NewRequest(http.MethodPost, "/quotes", bytes.NewReader(readPayload(t))),
		httptest.NewRequest(http.MethodGet, "/policies", nil),
	} {
		request.Header.Set("Content-Type", "application/json")
		router.ServeHTTP(httptest.NewRecorder(), request)
	}

	exposition := scrapeRouter(t, router)
	for _, want := range []string{
		`http_server_request_duration_seconds_count{code="200",method="GET",route="/quotes/{id}"} 1`,
		`http_server_request_duration_seconds_count{code="404",method="GET",route="/quotes/{id}"} 1`,
		`http_server_request_duration_seconds_count{code="201",method="POST",route="/quotes"} 1`,
		`http_server_request_duration_seconds_count{code="404",method="GET",route=""} 1`,
	} {
		if !strings.Contains(exposition, want+"\n") {
			t.Errorf("expected %q in:\n%s", want, exposition)
		}
	}
}

func TestRequestMetricsDuration(t *testing.T) {
	synctest.Test(t, func(t *testing.T) {
		metrics := observability.NewMetrics()
		handler := withMetrics(metrics, http.HandlerFunc(func(http.ResponseWriter, *http.Request) {
			time.Sleep(1500 * time.Microsecond)
		}))

		handler.ServeHTTP(httptest.NewRecorder(), httptest.NewRequest(http.MethodGet, "/anything", nil))

		recorder := httptest.NewRecorder()
		metrics.Handler().ServeHTTP(recorder, httptest.NewRequest(http.MethodGet, "/metrics", nil))
		if want := `http_server_request_duration_seconds_sum{code="200",method="GET",route=""} 0.0015` + "\n"; !strings.Contains(recorder.Body.String(), want) {
			t.Fatalf("expected %q in:\n%s", want, recorder.Body)
		}
	})
}

func TestRoute(t *testing.T) {
	for pattern, want := range map[string]string{
		"GET /quotes/{id}": "/quotes/{id}",
		"/docs/":           "/docs/",
		"":                 "",
	} {
		request := httptest.NewRequest(http.MethodGet, "/", nil)
		request.Pattern = pattern

		if got := route(request); got != want {
			t.Errorf("route of %q = %q, want %q", pattern, got, want)
		}
	}
}
