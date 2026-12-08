package catalog

import (
	"time"

	"github.com/gabrielparanhosdev/insurance-quote-api/internal/domain"
)

type productDTO struct {
	ID        string    `json:"id"`
	Name      string    `json:"name"`
	CreatedAt time.Time `json:"created_at"`
	Active    bool      `json:"active"`
	Offers    []string  `json:"offers"`
}

type offerDTO struct {
	ID                   string             `json:"id"`
	ProductID            string             `json:"product_id"`
	Name                 string             `json:"name"`
	CreatedAt            time.Time          `json:"created_at"`
	Active               bool               `json:"active"`
	Coverages            map[string]float64 `json:"coverages"`
	Assistances          []string           `json:"assistances"`
	MonthlyPremiumAmount premiumRangeDTO    `json:"monthly_premium_amount"`
}

type premiumRangeDTO struct {
	MaxAmount       float64 `json:"max_amount"`
	MinAmount       float64 `json:"min_amount"`
	SuggestedAmount float64 `json:"suggested_amount"`
}

func (p productDTO) toDomain() domain.Product {
	return domain.Product{
		ID:        p.ID,
		Name:      p.Name,
		CreatedAt: p.CreatedAt,
		Active:    p.Active,
		Offers:    p.Offers,
	}
}

func (o offerDTO) toDomain() domain.Offer {
	coverages := make(map[string]domain.Money, len(o.Coverages))
	for name, amount := range o.Coverages {
		coverages[name] = domain.MoneyFromFloat(amount)
	}

	return domain.Offer{
		ID:          o.ID,
		ProductID:   o.ProductID,
		Name:        o.Name,
		CreatedAt:   o.CreatedAt,
		Active:      o.Active,
		Coverages:   coverages,
		Assistances: o.Assistances,
		MonthlyPremiumAmount: domain.PremiumRange{
			Min:       domain.MoneyFromFloat(o.MonthlyPremiumAmount.MinAmount),
			Max:       domain.MoneyFromFloat(o.MonthlyPremiumAmount.MaxAmount),
			Suggested: domain.MoneyFromFloat(o.MonthlyPremiumAmount.SuggestedAmount),
		},
	}
}

func newProductDTO(product domain.Product) productDTO {
	return productDTO{
		ID:        product.ID,
		Name:      product.Name,
		CreatedAt: product.CreatedAt,
		Active:    product.Active,
		Offers:    product.Offers,
	}
}

func newOfferDTO(offer domain.Offer) offerDTO {
	coverages := make(map[string]float64, len(offer.Coverages))
	for name, amount := range offer.Coverages {
		coverages[name] = amount.Float64()
	}

	return offerDTO{
		ID:          offer.ID,
		ProductID:   offer.ProductID,
		Name:        offer.Name,
		CreatedAt:   offer.CreatedAt,
		Active:      offer.Active,
		Coverages:   coverages,
		Assistances: offer.Assistances,
		MonthlyPremiumAmount: premiumRangeDTO{
			MaxAmount:       offer.MonthlyPremiumAmount.Max.Float64(),
			MinAmount:       offer.MonthlyPremiumAmount.Min.Float64(),
			SuggestedAmount: offer.MonthlyPremiumAmount.Suggested.Float64(),
		},
	}
}
