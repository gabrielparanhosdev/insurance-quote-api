package memory

import (
	"time"

	"github.com/gabrielparanhosdev/insurance-quote-api/internal/domain"
)

func SeedCatalog() *Catalog {
	createdAt := time.Date(2021, 7, 1, 0, 0, 0, 0, time.UTC)

	product := domain.Product{
		ID:        "1b2da7cc-b367-4196-8a78-9cfeec21f587",
		Name:      "Seguro de Vida",
		CreatedAt: createdAt,
		Active:    true,
		Offers: []string{
			"adc56d77-348c-4bf0-908f-22d402ee715c",
			"bdc56d77-348c-4bf0-908f-22d402ee715c",
			"cdc56d77-348c-4bf0-908f-22d402ee715c",
		},
	}

	offer := domain.Offer{
		ID:        "adc56d77-348c-4bf0-908f-22d402ee715c",
		ProductID: product.ID,
		Name:      "Seguro de Vida Familiar",
		CreatedAt: createdAt,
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

	return NewCatalog([]domain.Product{product}, []domain.Offer{offer})
}
