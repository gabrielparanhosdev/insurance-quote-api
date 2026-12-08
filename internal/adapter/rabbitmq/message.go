package rabbitmq

import (
	"time"

	"github.com/gabrielparanhosdev/insurance-quote-api/internal/domain"
)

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
