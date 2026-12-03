package httpapi

import (
	"bytes"
	"net/http"
	"net/http/httptest"
	"testing"

	"github.com/gabrielparanhosdev/insurance-quote-api/internal/domain"
)

func newTestRouter(t *testing.T) http.Handler {
	t.Helper()
	quote := loadQuoteRequest(t).toDomain()
	quote.ID = 22345
	getter := &fakeGetter{quotes: map[int64]domain.Quote{22345: quote}}
	return NewRouter(&fakeCreator{}, getter, discardLogger())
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
	}

	router := newTestRouter(t)
	for _, tt := range tests {
		t.Run(tt.name, func(t *testing.T) {
			recorder := httptest.NewRecorder()
			request := httptest.NewRequest(tt.method, tt.path, bytes.NewReader(tt.body))

			router.ServeHTTP(recorder, request)

			if recorder.Code != tt.wantStatus {
				t.Fatalf("%s %s = %d, want %d", tt.method, tt.path, recorder.Code, tt.wantStatus)
			}
		})
	}
}
