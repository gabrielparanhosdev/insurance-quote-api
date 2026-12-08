package rabbitmq

import (
	"encoding/json"
	"errors"
	"fmt"
	"time"

	"github.com/gabrielparanhosdev/insurance-quote-api/internal/domain"
)

var errInvalidMessage = errors.New("invalid policy.issued message")

type quoteMessage struct {
	ID                        int64              `json:"id"`
	InsurancePolicyID         *int64             `json:"insurance_policy_id"`
	ProductID                 string             `json:"product_id"`
	OfferID                   string             `json:"offer_id"`
	Category                  string             `json:"category"`
	CreatedAt                 time.Time          `json:"created_at"`
	UpdatedAt                 time.Time          `json:"updated_at"`
	TotalMonthlyPremiumAmount float64            `json:"total_monthly_premium_amount"`
	TotalCoverageAmount       float64            `json:"total_coverage_amount"`
	Coverages                 map[string]float64 `json:"coverages"`
	Assistances               []string           `json:"assistances"`
	Customer                  customerMessage    `json:"customer"`
}

type customerMessage struct {
	DocumentNumber string `json:"document_number"`
	Name           string `json:"name"`
	Type           string `json:"type"`
	Gender         string `json:"gender"`
	DateOfBirth    string `json:"date_of_birth"`
	Email          string `json:"email"`
	PhoneNumber    int64  `json:"phone_number"`
}

func newQuoteMessage(quote domain.Quote) quoteMessage {
	coverages := make(map[string]float64, len(quote.Coverages))
	for name, amount := range quote.Coverages {
		coverages[name] = amount.Float64()
	}

	return quoteMessage{
		ID:                        quote.ID,
		InsurancePolicyID:         quote.InsurancePolicyID,
		ProductID:                 quote.ProductID,
		OfferID:                   quote.OfferID,
		Category:                  string(quote.Category),
		CreatedAt:                 quote.CreatedAt,
		UpdatedAt:                 quote.UpdatedAt,
		TotalMonthlyPremiumAmount: quote.TotalMonthlyPremiumAmount.Float64(),
		TotalCoverageAmount:       quote.TotalCoverageAmount.Float64(),
		Coverages:                 coverages,
		Assistances:               quote.Assistances,
		Customer:                  customerMessage(quote.Customer),
	}
}

type policyIssuedMessage struct {
	PolicyID int64
	QuoteID  int64
	IssuedAt time.Time
}

func decodePolicyIssued(body []byte) (policyIssuedMessage, error) {
	var message struct {
		PolicyID *int64     `json:"policy_id"`
		QuoteID  *int64     `json:"quote_id"`
		IssuedAt *time.Time `json:"issued_at"`
	}
	if err := json.Unmarshal(body, &message); err != nil {
		return policyIssuedMessage{}, fmt.Errorf("%w: %w", errInvalidMessage, err)
	}
	if message.PolicyID == nil || message.QuoteID == nil || message.IssuedAt == nil {
		return policyIssuedMessage{}, fmt.Errorf("%w: policy_id, quote_id and issued_at are required", errInvalidMessage)
	}
	if *message.PolicyID <= 0 || *message.QuoteID <= 0 {
		return policyIssuedMessage{}, fmt.Errorf("%w: policy_id and quote_id must be positive", errInvalidMessage)
	}
	return policyIssuedMessage{
		PolicyID: *message.PolicyID,
		QuoteID:  *message.QuoteID,
		IssuedAt: *message.IssuedAt,
	}, nil
}
