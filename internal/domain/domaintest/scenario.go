package domaintest

import (
	"time"

	"github.com/gabrielparanhosdev/insurance-quote-api/internal/domain"
)

func ValidScenario() (domain.Quote, domain.Product, domain.Offer) {
	productID := "1b2da7cc-b367-4196-8a78-9cfeec21f587"
	offerID := "adc56d77-348c-4bf0-908f-22d402ee715c"
	catalogCreatedAt := time.Date(2021, 7, 1, 0, 0, 0, 0, time.UTC)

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
		Customer: domain.Customer{
			DocumentNumber: "36205578900",
			Name:           "John Wick",
			Type:           "NATURAL",
			Gender:         "MALE",
			DateOfBirth:    "1973-05-02",
			Email:          "johnwick@gmail.com",
			PhoneNumber:    11950503030,
		},
	}

	product := domain.Product{
		ID:        productID,
		Name:      "Seguro de Vida",
		CreatedAt: catalogCreatedAt,
		Active:    true,
		Offers: []string{
			offerID,
			"bdc56d77-348c-4bf0-908f-22d402ee715c",
			"cdc56d77-348c-4bf0-908f-22d402ee715c",
		},
	}

	offer := domain.Offer{
		ID:        offerID,
		ProductID: productID,
		Name:      "Seguro de Vida Familiar",
		CreatedAt: catalogCreatedAt,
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
