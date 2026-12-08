package httpapi

import (
	"bytes"
	"cmp"
	"context"
	"errors"
	"io"
	"net/http"
	"net/http/httptest"
	"testing"

	"github.com/getkin/kin-openapi/openapi3"
	"github.com/getkin/kin-openapi/openapi3filter"
	"github.com/getkin/kin-openapi/routers"
	"github.com/getkin/kin-openapi/routers/gorillamux"

	"github.com/gabrielparanhosdev/insurance-quote-api/internal/domain"
	"github.com/gabrielparanhosdev/insurance-quote-api/internal/observability"
	"github.com/gabrielparanhosdev/insurance-quote-api/internal/testsupport"
)

func loadContract(t *testing.T) routers.Router {
	t.Helper()
	ctx := context.Background()
	loader := openapi3.NewLoader()
	doc, err := loader.LoadFromFile(testsupport.ProjectPath(t, "api", "openapi.yaml"))
	if err != nil {
		t.Fatalf("load contract: %v", err)
	}
	if err := doc.Validate(ctx); err != nil {
		t.Fatalf("invalid contract: %v", err)
	}
	router, err := gorillamux.NewRouter(doc)
	if err != nil {
		t.Fatalf("contract router: %v", err)
	}
	return router
}

func TestContract(t *testing.T) {
	contract := loadContract(t)

	storedQuote := loadQuoteRequest(t).toDomain()
	storedQuote.ID = 22345
	policyID := int64(756969)
	storedQuote.InsurancePolicyID = &policyID

	validationErr := &domain.ValidationError{Violations: []domain.Violation{
		{Field: domain.FieldAssistances, Message: domain.MsgAssistanceNotOffered, Value: "Guincho"},
		{Field: domain.FieldTotalMonthlyPremiumAmount, Message: domain.MsgPremiumBelowMinimum, Value: "49.99"},
	}}

	tests := []struct {
		name            string
		method          string
		path            string
		body            []byte
		creator         *fakeCreator
		getter          *fakeGetter
		checks          map[string]ReadinessCheck
		validateRequest bool
		contentType     string
		wantStatus      int
	}{
		{name: "health", method: http.MethodGet, path: "/health", validateRequest: true, wantStatus: http.StatusOK},
		{name: "ready", method: http.MethodGet, path: "/ready", checks: map[string]ReadinessCheck{"database": up}, validateRequest: true, wantStatus: http.StatusOK},
		{name: "metrics", method: http.MethodGet, path: "/metrics", validateRequest: true, wantStatus: http.StatusOK},
		{name: "not ready", method: http.MethodGet, path: "/ready", checks: map[string]ReadinessCheck{"database": down}, validateRequest: true, wantStatus: http.StatusServiceUnavailable},
		{name: "create quote", method: http.MethodPost, path: "/quotes", body: readPayload(t), validateRequest: true, wantStatus: http.StatusCreated},
		{name: "create quote with malformed body", method: http.MethodPost, path: "/quotes", body: []byte(`{"product_id": `), wantStatus: http.StatusBadRequest},
		{name: "create quote missing required fields", method: http.MethodPost, path: "/quotes", body: []byte(`{}`), wantStatus: http.StatusBadRequest},
		{name: "create quote with unsupported media type", method: http.MethodPost, path: "/quotes", body: readPayload(t), contentType: "text/plain", wantStatus: http.StatusUnsupportedMediaType},
		{name: "create quote breaking rules", method: http.MethodPost, path: "/quotes", body: readPayload(t), creator: &fakeCreator{err: validationErr}, validateRequest: true, wantStatus: http.StatusUnprocessableEntity},
		{name: "create quote unexpected error", method: http.MethodPost, path: "/quotes", body: readPayload(t), creator: &fakeCreator{err: errors.New("boom")}, validateRequest: true, wantStatus: http.StatusInternalServerError},
		{name: "get quote", method: http.MethodGet, path: "/quotes/22345", validateRequest: true, wantStatus: http.StatusOK},
		{name: "get quote with invalid id", method: http.MethodGet, path: "/quotes/abc", wantStatus: http.StatusBadRequest},
		{name: "get missing quote", method: http.MethodGet, path: "/quotes/42", validateRequest: true, wantStatus: http.StatusNotFound},
		{name: "get quote unexpected error", method: http.MethodGet, path: "/quotes/1", getter: &fakeGetter{err: errors.New("boom")}, validateRequest: true, wantStatus: http.StatusInternalServerError},
	}

	for _, tt := range tests {
		t.Run(tt.name, func(t *testing.T) {
			creator := tt.creator
			if creator == nil {
				creator = &fakeCreator{}
			}
			getter := tt.getter
			if getter == nil {
				getter = &fakeGetter{quotes: map[int64]domain.Quote{storedQuote.ID: storedQuote}}
			}
			api := NewRouter(creator, getter, tt.checks, testDocs, discardLogger(), observability.NewMetrics())

			request := httptest.NewRequest(tt.method, tt.path, bytes.NewReader(tt.body))
			if tt.body != nil {
				request.Header.Set("Content-Type", cmp.Or(tt.contentType, "application/json"))
			}
			recorder := httptest.NewRecorder()
			api.ServeHTTP(recorder, request)

			if recorder.Code != tt.wantStatus {
				t.Fatalf("expected %d, got %d: %s", tt.wantStatus, recorder.Code, recorder.Body)
			}
			validateAgainstContract(t, contract, tt.method, tt.path, tt.body, tt.validateRequest, recorder)
		})
	}
}

func validateAgainstContract(t *testing.T, contract routers.Router, method, path string, body []byte, validateRequest bool, recorder *httptest.ResponseRecorder) {
	t.Helper()
	ctx := context.Background()

	request := httptest.NewRequest(method, path, bytes.NewReader(body))
	if body != nil {
		request.Header.Set("Content-Type", "application/json")
	}
	route, pathParams, err := contract.FindRoute(request)
	if err != nil {
		t.Fatalf("route %s %s not in contract: %v", method, path, err)
	}

	requestInput := &openapi3filter.RequestValidationInput{
		Request:    request,
		PathParams: pathParams,
		Route:      route,
		Options:    &openapi3filter.Options{AuthenticationFunc: openapi3filter.NoopAuthenticationFunc},
	}
	if validateRequest {
		if err := openapi3filter.ValidateRequest(ctx, requestInput); err != nil {
			t.Fatalf("request does not match contract: %v", err)
		}
	}

	responseInput := &openapi3filter.ResponseValidationInput{
		RequestValidationInput: requestInput,
		Status:                 recorder.Code,
		Header:                 recorder.Header(),
		Body:                   io.NopCloser(bytes.NewReader(recorder.Body.Bytes())),
		Options:                &openapi3filter.Options{IncludeResponseStatus: true},
	}
	if err := openapi3filter.ValidateResponse(ctx, responseInput); err != nil {
		t.Fatalf("response does not match contract: %v\nbody: %s", err, recorder.Body)
	}
}
