package httpapi

import (
	"time"

	"github.com/gabrielparanhosdev/insurance-quote-api/internal/domain"
)

type customerDTO struct {
	DocumentNumber string `json:"document_number" validate:"required"`
	Name           string `json:"name" validate:"required"`
	Type           string `json:"type" validate:"required"`
	Gender         string `json:"gender" validate:"required"`
	DateOfBirth    string `json:"date_of_birth" validate:"required,datetime=2006-01-02"`
	Email          string `json:"email" validate:"required,email"`
	PhoneNumber    int64  `json:"phone_number" validate:"required"`
}

type quoteRequest struct {
	ProductID                 string             `json:"product_id" validate:"required"`
	OfferID                   string             `json:"offer_id" validate:"required"`
	Category                  string             `json:"category" validate:"required"`
	TotalMonthlyPremiumAmount *float64           `json:"total_monthly_premium_amount" validate:"required"`
	TotalCoverageAmount       *float64           `json:"total_coverage_amount" validate:"required"`
	Coverages                 map[string]float64 `json:"coverages" validate:"required"`
	Assistances               []string           `json:"assistances" validate:"required"`
	Customer                  customerDTO        `json:"customer" validate:"required"`
}

type quoteResponse struct {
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
	Customer                  customerDTO        `json:"customer"`
}

func (r quoteRequest) toDomain() domain.Quote {
	coverages := make(map[string]domain.Money, len(r.Coverages))
	for name, amount := range r.Coverages {
		coverages[name] = domain.MoneyFromFloat(amount)
	}

	return domain.Quote{
		ProductID:                 r.ProductID,
		OfferID:                   r.OfferID,
		Category:                  domain.Category(r.Category),
		TotalMonthlyPremiumAmount: domain.MoneyFromFloat(*r.TotalMonthlyPremiumAmount),
		TotalCoverageAmount:       domain.MoneyFromFloat(*r.TotalCoverageAmount),
		Coverages:                 coverages,
		Assistances:               r.Assistances,
		Customer:                  domain.Customer(r.Customer),
	}
}

func newQuoteResponse(quote domain.Quote) quoteResponse {
	coverages := make(map[string]float64, len(quote.Coverages))
	for name, amount := range quote.Coverages {
		coverages[name] = amount.Float64()
	}

	return quoteResponse{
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
		Customer:                  customerDTO(quote.Customer),
	}
}
