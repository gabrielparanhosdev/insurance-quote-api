package httpapi

import (
	"encoding/json"
	"os"
	"testing"
	"time"

	"github.com/gabrielparanhosdev/insurance-quote-api/internal/domain"
)

func loadQuoteRequest(t *testing.T) quoteRequest {
	t.Helper()
	payload, err := os.ReadFile("testdata/quote_request.json")
	if err != nil {
		t.Fatalf("read payload: %v", err)
	}
	var request quoteRequest
	if err := json.Unmarshal(payload, &request); err != nil {
		t.Fatalf("unmarshal payload: %v", err)
	}
	return request
}

func TestQuoteRequestToDomain(t *testing.T) {
	request := loadQuoteRequest(t)

	quote := request.toDomain()

	if quote.ProductID != "1b2da7cc-b367-4196-8a78-9cfeec21f587" || quote.OfferID != "adc56d77-348c-4bf0-908f-22d402ee715c" {
		t.Fatalf("unexpected ids: %s %s", quote.ProductID, quote.OfferID)
	}
	if quote.Category != "HOME" {
		t.Fatalf("expected HOME, got %s", quote.Category)
	}
	if quote.TotalMonthlyPremiumAmount != 7525 {
		t.Fatalf("expected premium 7525 cents, got %d", quote.TotalMonthlyPremiumAmount)
	}
	if quote.TotalCoverageAmount != 82500000 {
		t.Fatalf("expected total 82500000 cents, got %d", quote.TotalCoverageAmount)
	}
	if quote.Coverages["Incêndio"] != 25000000 || len(quote.Coverages) != 3 {
		t.Fatalf("unexpected coverages: %v", quote.Coverages)
	}
	if len(quote.Assistances) != 3 || quote.Assistances[2] != "Chaveiro 24h" {
		t.Fatalf("unexpected assistances: %v", quote.Assistances)
	}
	want := domain.Customer{
		DocumentNumber: "36205578900",
		Name:           "John Wick",
		Type:           "NATURAL",
		Gender:         "MALE",
		DateOfBirth:    "1973-05-02",
		Email:          "johnwick@gmail.com",
		PhoneNumber:    11950503030,
	}
	if quote.Customer != want {
		t.Fatalf("expected %v, got %v", want, quote.Customer)
	}
}

func TestNewQuoteResponse(t *testing.T) {
	request := loadQuoteRequest(t)
	quote := request.toDomain()
	quote.ID = 22345
	quote.CreatedAt = time.Date(2024, 5, 22, 20, 37, 17, 0, time.UTC)
	quote.UpdatedAt = quote.CreatedAt

	t.Run("without policy", func(t *testing.T) {
		body, err := json.Marshal(newQuoteResponse(quote))
		if err != nil {
			t.Fatalf("marshal: %v", err)
		}

		var got map[string]any
		if err := json.Unmarshal(body, &got); err != nil {
			t.Fatalf("unmarshal: %v", err)
		}
		if got["id"] != float64(22345) {
			t.Fatalf("expected id 22345, got %v", got["id"])
		}
		if value, ok := got["insurance_policy_id"]; !ok || value != nil {
			t.Fatalf("expected insurance_policy_id null, got %v", value)
		}
		if got["total_monthly_premium_amount"] != 75.25 || got["total_coverage_amount"] != 825000.0 {
			t.Fatalf("unexpected amounts: %v %v", got["total_monthly_premium_amount"], got["total_coverage_amount"])
		}
		if got["created_at"] != "2024-05-22T20:37:17Z" {
			t.Fatalf("unexpected created_at: %v", got["created_at"])
		}
		coverages := got["coverages"].(map[string]any)
		if coverages["Incêndio"] != 250000.0 {
			t.Fatalf("unexpected coverages: %v", coverages)
		}
		customer := got["customer"].(map[string]any)
		if customer["document_number"] != "36205578900" || customer["phone_number"] != float64(11950503030) {
			t.Fatalf("unexpected customer: %v", customer)
		}
	})

	t.Run("with policy", func(t *testing.T) {
		policyID := int64(756969)
		quote.InsurancePolicyID = &policyID

		response := newQuoteResponse(quote)

		if response.InsurancePolicyID == nil || *response.InsurancePolicyID != 756969 {
			t.Fatalf("expected policy 756969, got %v", response.InsurancePolicyID)
		}
	})
}
