package httpapi

import (
	"bytes"
	"context"
	"encoding/json"
	"errors"
	"io"
	"log/slog"
	"net/http"
	"net/http/httptest"
	"os"
	"strings"
	"testing"

	"github.com/gabrielparanhosdev/insurance-quote-api/internal/domain"
)

type fakeCreator struct {
	received []domain.Quote
	err      error
}

func (f *fakeCreator) Execute(_ context.Context, quote domain.Quote) (domain.Quote, error) {
	f.received = append(f.received, quote)
	if f.err != nil {
		return domain.Quote{}, f.err
	}
	quote.ID = 1
	return quote, nil
}

func discardLogger() *slog.Logger {
	return slog.New(slog.NewTextHandler(io.Discard, nil))
}

func readPayload(t *testing.T) []byte {
	t.Helper()
	payload, err := os.ReadFile("testdata/quote_request.json")
	if err != nil {
		t.Fatalf("read payload: %v", err)
	}
	return payload
}

func postQuote(t *testing.T, creator *fakeCreator, body []byte) *httptest.ResponseRecorder {
	t.Helper()
	handler := newQuoteHandler(creator, discardLogger())
	request := httptest.NewRequest(http.MethodPost, "/quotes", bytes.NewReader(body))
	recorder := httptest.NewRecorder()
	handler.create(recorder, request)
	return recorder
}

func decodeProblem(t *testing.T, recorder *httptest.ResponseRecorder) problemDetails {
	t.Helper()
	if got := recorder.Header().Get("Content-Type"); got != "application/problem+json" {
		t.Fatalf("expected application/problem+json, got %q", got)
	}
	var problem problemDetails
	if err := json.Unmarshal(recorder.Body.Bytes(), &problem); err != nil {
		t.Fatalf("decode problem: %v", err)
	}
	return problem
}

func TestCreateQuoteHandler(t *testing.T) {
	t.Run("created", func(t *testing.T) {
		creator := &fakeCreator{}

		recorder := postQuote(t, creator, readPayload(t))

		if recorder.Code != http.StatusCreated {
			t.Fatalf("expected 201, got %d: %s", recorder.Code, recorder.Body)
		}
		if got := recorder.Header().Get("Content-Type"); got != "application/json" {
			t.Fatalf("expected application/json, got %q", got)
		}
		if got := recorder.Header().Get("Location"); got != "/quotes/1" {
			t.Fatalf("expected Location /quotes/1, got %q", got)
		}
		var response quoteResponse
		if err := json.Unmarshal(recorder.Body.Bytes(), &response); err != nil {
			t.Fatalf("decode response: %v", err)
		}
		if response.ID != 1 || response.TotalMonthlyPremiumAmount != 75.25 {
			t.Fatalf("unexpected response: %+v", response)
		}
		if len(creator.received) != 1 || creator.received[0].TotalMonthlyPremiumAmount != 7525 {
			t.Fatalf("expected use case to receive premium 7525, got %v", creator.received)
		}
	})

	t.Run("malformed json", func(t *testing.T) {
		creator := &fakeCreator{}

		recorder := postQuote(t, creator, []byte(`{"product_id": `))

		if recorder.Code != http.StatusBadRequest {
			t.Fatalf("expected 400, got %d", recorder.Code)
		}
		problem := decodeProblem(t, recorder)
		if problem.Status != http.StatusBadRequest {
			t.Fatalf("expected status 400 in body, got %d", problem.Status)
		}
		if len(creator.received) != 0 {
			t.Fatalf("expected use case not called, got %v", creator.received)
		}
	})

	t.Run("validation error", func(t *testing.T) {
		creator := &fakeCreator{err: &domain.ValidationError{Violations: []domain.Violation{
			{Field: domain.FieldProductID, Message: domain.MsgProductInactive, Value: "p-1"},
			{Field: domain.FieldAssistances, Message: domain.MsgAssistanceNotOffered, Value: "Guincho"},
		}}}

		recorder := postQuote(t, creator, readPayload(t))

		if recorder.Code != http.StatusUnprocessableEntity {
			t.Fatalf("expected 422, got %d", recorder.Code)
		}
		problem := decodeProblem(t, recorder)
		want := []violationDTO{
			{Field: domain.FieldProductID, Message: domain.MsgProductInactive, Value: "p-1"},
			{Field: domain.FieldAssistances, Message: domain.MsgAssistanceNotOffered, Value: "Guincho"},
		}
		if len(problem.Violations) != len(want) || problem.Violations[0] != want[0] || problem.Violations[1] != want[1] {
			t.Fatalf("expected %v, got %v", want, problem.Violations)
		}
	})

	t.Run("unexpected error", func(t *testing.T) {
		creator := &fakeCreator{err: errors.New("save quote: connection refused")}

		recorder := postQuote(t, creator, readPayload(t))

		if recorder.Code != http.StatusInternalServerError {
			t.Fatalf("expected 500, got %d", recorder.Code)
		}
		problem := decodeProblem(t, recorder)
		if strings.Contains(recorder.Body.String(), "connection refused") || problem.Detail == "" {
			t.Fatalf("expected generic detail without internals, got %q", recorder.Body.String())
		}
	})
}
