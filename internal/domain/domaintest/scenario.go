package domaintest

import "github.com/gabrielparanhosdev/insurance-quote-api/internal/domain"

func ValidScenario() (domain.Quote, domain.Product, domain.Offer) {
	productID := "1b2da7cc-b367-4196-8a78-9cfeec21f587"
	offerID := "adc56d77-348c-4bf0-908f-22d402ee715c"

	quote := domain.Quote{
		ProductID:                 productID,
		OfferID:                   offerID,
		Category:                  "HOME",
		TotalMonthlyPremiumAmount: domain.MoneyFromFloat(75.25),
		TotalCoverageAmount:       domain.MoneyFromFloat(825000),
		Coverages: map[string]domain.Money{
			"Incêndio":                domain.MoneyFromFloat(250000),
			"Desastres naturais":      domain.MoneyFromFloat(500000),
			"Responsabiliadade civil": domain.MoneyFromFloat(75000),
		},
		Assistances: []string{"Encanador", "Eletricista", "Chaveiro 24h"},
	}

	product := domain.Product{
		ID:     productID,
		Name:   "Seguro Residencial",
		Active: true,
		Offers: []string{offerID},
	}

	offer := domain.Offer{
		ID:        offerID,
		ProductID: productID,
		Name:      "Oferta Especial",
		Active:    true,
		Coverages: map[string]domain.Money{
			"Incêndio":                domain.MoneyFromFloat(500000),
			"Desastres naturais":      domain.MoneyFromFloat(600000),
			"Responsabiliadade civil": domain.MoneyFromFloat(80000),
			"Roubo":                   domain.MoneyFromFloat(100000),
		},
		Assistances: []string{"Encanador", "Eletricista", "Chaveiro 24h", "Assistência Funerária"},
		MonthlyPremiumAmount: domain.PremiumRange{
			Min:       domain.MoneyFromFloat(50),
			Max:       domain.MoneyFromFloat(100.74),
			Suggested: domain.MoneyFromFloat(60.25),
		},
	}

	return quote, product, offer
}
