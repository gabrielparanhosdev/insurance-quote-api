package httpapi

import (
	"bytes"
	"cmp"
	"context"
	"encoding/json"
	"errors"
	"fmt"
	"io"
	"log/slog"
	"net/http"
	"net/http/httptest"
	"os"
	"slices"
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

type fakeGetter struct {
	quotes    map[int64]domain.Quote
	err       error
	requested []int64
}

func (f *fakeGetter) Execute(_ context.Context, id int64) (domain.Quote, error) {
	f.requested = append(f.requested, id)
	if f.err != nil {
		return domain.Quote{}, f.err
	}
	quote, ok := f.quotes[id]
	if !ok {
		return domain.Quote{}, fmt.Errorf("find quote %d: %w", id, domain.ErrQuoteNotFound)
	}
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

func decodePayload(t *testing.T) map[string]any {
	t.Helper()
	var payload map[string]any
	if err := json.Unmarshal(readPayload(t), &payload); err != nil {
		t.Fatalf("decode payload: %v", err)
	}
	return payload
}

func encodePayload(t *testing.T, payload map[string]any) []byte {
	t.Helper()
	body, err := json.Marshal(payload)
	if err != nil {
		t.Fatalf("encode payload: %v", err)
	}
	return body
}

func payloadWithout(t *testing.T, fields ...string) []byte {
	t.Helper()
	payload := decodePayload(t)
	for _, field := range fields {
		if nested, ok := strings.CutPrefix(field, "customer."); ok {
			delete(payload["customer"].(map[string]any), nested)
			continue
		}
		delete(payload, field)
	}
	return encodePayload(t, payload)
}

func payloadWith(t *testing.T, field string, value any) []byte {
	t.Helper()
	payload := decodePayload(t)
	if nested, ok := strings.CutPrefix(field, "customer."); ok {
		payload["customer"].(map[string]any)[nested] = value
		return encodePayload(t, payload)
	}
	payload[field] = value
	return encodePayload(t, payload)
}

func postQuote(t *testing.T, creator *fakeCreator, body []byte) *httptest.ResponseRecorder {
	t.Helper()
	handler := newQuoteHandler(creator, &fakeGetter{}, discardLogger())
	request := httptest.NewRequest(http.MethodPost, "/quotes", bytes.NewReader(body))
	request.Header.Set("Content-Type", "application/json")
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

	t.Run("missing required fields", func(t *testing.T) {
		creator := &fakeCreator{}
		body := payloadWithout(t, "offer_id", "total_monthly_premium_amount", "customer.email")

		recorder := postQuote(t, creator, body)

		if recorder.Code != http.StatusBadRequest {
			t.Fatalf("expected 400, got %d: %s", recorder.Code, recorder.Body)
		}
		problem := decodeProblem(t, recorder)
		want := []violationDTO{
			{Field: "offer_id", Message: msgRequired},
			{Field: "total_monthly_premium_amount", Message: msgRequired},
			{Field: "customer.email", Message: msgRequired},
		}
		if !slices.Equal(problem.Violations, want) {
			t.Fatalf("expected %v, got %v", want, problem.Violations)
		}
		if len(creator.received) != 0 {
			t.Fatalf("expected use case not called, got %v", creator.received)
		}
	})

	t.Run("invalid customer formats", func(t *testing.T) {
		for _, tt := range []struct {
			field, value, message string
		}{
			{field: "customer.email", value: "john.wick", message: msgInvalidEmail},
			{field: "customer.email", value: "john@", message: msgInvalidEmail},
			{field: "customer.date_of_birth", value: "02/05/1973", message: msgInvalidDate},
			{field: "customer.date_of_birth", value: "1973-13-02", message: msgInvalidDate},
			{field: "customer.date_of_birth", value: "1973-5-2", message: msgInvalidDate},
		} {
			t.Run(tt.value, func(t *testing.T) {
				creator := &fakeCreator{}

				recorder := postQuote(t, creator, payloadWith(t, tt.field, tt.value))

				if recorder.Code != http.StatusBadRequest {
					t.Fatalf("expected 400, got %d: %s", recorder.Code, recorder.Body)
				}
				want := []violationDTO{{Field: tt.field, Message: tt.message}}
				if got := decodeProblem(t, recorder).Violations; !slices.Equal(got, want) {
					t.Fatalf("expected %v, got %v", want, got)
				}
				if len(creator.received) != 0 {
					t.Fatalf("expected use case not called, got %v", creator.received)
				}
			})
		}
	})

	t.Run("content type must be json", func(t *testing.T) {
		for _, tt := range []struct {
			contentType string
			wantStatus  int
		}{
			{contentType: "", wantStatus: http.StatusUnsupportedMediaType},
			{contentType: "text/plain", wantStatus: http.StatusUnsupportedMediaType},
			{contentType: "application/xml", wantStatus: http.StatusUnsupportedMediaType},
			{contentType: "application/json-patch+json", wantStatus: http.StatusUnsupportedMediaType},
			{contentType: "application/json", wantStatus: http.StatusCreated},
			{contentType: "Application/JSON; charset=utf-8", wantStatus: http.StatusCreated},
		} {
			t.Run(cmp.Or(tt.contentType, "missing"), func(t *testing.T) {
				creator := &fakeCreator{}
				handler := newQuoteHandler(creator, &fakeGetter{}, discardLogger())
				request := httptest.NewRequest(http.MethodPost, "/quotes", bytes.NewReader(readPayload(t)))
				request.Header.Set("Content-Type", tt.contentType)
				recorder := httptest.NewRecorder()

				handler.create(recorder, request)

				if recorder.Code != tt.wantStatus {
					t.Fatalf("expected %d, got %d: %s", tt.wantStatus, recorder.Code, recorder.Body)
				}
				if tt.wantStatus == http.StatusUnsupportedMediaType {
					if decodeProblem(t, recorder).Status != http.StatusUnsupportedMediaType || len(creator.received) != 0 {
						t.Fatalf("expected 415 problem without calling the use case, got %s", recorder.Body)
					}
				}
			})
		}
	})

	t.Run("zero amount is present, not missing", func(t *testing.T) {
		creator := &fakeCreator{}
		body := payloadWith(t, "total_monthly_premium_amount", 0)

		recorder := postQuote(t, creator, body)

		if recorder.Code != http.StatusCreated {
			t.Fatalf("expected 201, got %d: %s", recorder.Code, recorder.Body)
		}
		if len(creator.received) != 1 || creator.received[0].TotalMonthlyPremiumAmount != 0 {
			t.Fatalf("expected use case to receive premium 0, got %v", creator.received)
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
		if problem.Detail != "quote breaks one or more catalog rules" {
			t.Fatalf("expected generic catalog rules detail, got %q", problem.Detail)
		}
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
		var logs bytes.Buffer
		handler := newQuoteHandler(creator, &fakeGetter{}, slog.New(slog.NewTextHandler(&logs, nil)))
		request := httptest.NewRequest(http.MethodPost, "/quotes", bytes.NewReader(readPayload(t)))
		request.Header.Set("Content-Type", "application/json")
		recorder := httptest.NewRecorder()

		handler.create(recorder, request)

		if recorder.Code != http.StatusInternalServerError {
			t.Fatalf("expected 500, got %d", recorder.Code)
		}
		problem := decodeProblem(t, recorder)
		if strings.Contains(recorder.Body.String(), "connection refused") || problem.Detail == "" {
			t.Fatalf("expected generic detail without internals, got %q", recorder.Body.String())
		}
		if !strings.Contains(logs.String(), "msgid=quote.create_failed") || !strings.Contains(logs.String(), "connection refused") {
			t.Fatalf("expected the failure logged with its cause, got %q", logs.String())
		}
	})
}

func getQuote(t *testing.T, getter *fakeGetter, id string) *httptest.ResponseRecorder {
	t.Helper()
	handler := newQuoteHandler(&fakeCreator{}, getter, discardLogger())
	request := httptest.NewRequest(http.MethodGet, "/quotes/"+id, nil)
	request.SetPathValue("id", id)
	recorder := httptest.NewRecorder()
	handler.get(recorder, request)
	return recorder
}

func TestGetQuoteHandler(t *testing.T) {
	t.Run("found", func(t *testing.T) {
		quote := loadQuoteRequest(t).toDomain()
		quote.ID = 22345
		getter := &fakeGetter{quotes: map[int64]domain.Quote{22345: quote}}

		recorder := getQuote(t, getter, "22345")

		if recorder.Code != http.StatusOK {
			t.Fatalf("expected 200, got %d: %s", recorder.Code, recorder.Body)
		}
		if got := recorder.Header().Get("Content-Type"); got != "application/json" {
			t.Fatalf("expected application/json, got %q", got)
		}
		var response quoteResponse
		if err := json.Unmarshal(recorder.Body.Bytes(), &response); err != nil {
			t.Fatalf("decode response: %v", err)
		}
		if response.ID != 22345 || response.ProductID != quote.ProductID {
			t.Fatalf("unexpected response: %+v", response)
		}
	})

	t.Run("not found", func(t *testing.T) {
		recorder := getQuote(t, &fakeGetter{}, "42")

		if recorder.Code != http.StatusNotFound {
			t.Fatalf("expected 404, got %d", recorder.Code)
		}
		problem := decodeProblem(t, recorder)
		if problem.Status != http.StatusNotFound {
			t.Fatalf("expected status 404 in body, got %d", problem.Status)
		}
	})

	for _, id := range []string{"abc", "0", "-1", "1.5"} {
		t.Run("invalid id "+id, func(t *testing.T) {
			getter := &fakeGetter{}

			recorder := getQuote(t, getter, id)

			if recorder.Code != http.StatusBadRequest {
				t.Fatalf("expected 400, got %d", recorder.Code)
			}
			decodeProblem(t, recorder)
			if len(getter.requested) != 0 {
				t.Fatalf("expected use case not called, got %v", getter.requested)
			}
		})
	}

	t.Run("unexpected error", func(t *testing.T) {
		recorder := getQuote(t, &fakeGetter{err: errors.New("find quote 1: connection refused")}, "1")

		if recorder.Code != http.StatusInternalServerError {
			t.Fatalf("expected 500, got %d", recorder.Code)
		}
		decodeProblem(t, recorder)
		if strings.Contains(recorder.Body.String(), "connection refused") {
			t.Fatalf("expected generic detail without internals, got %q", recorder.Body.String())
		}
	})
}
