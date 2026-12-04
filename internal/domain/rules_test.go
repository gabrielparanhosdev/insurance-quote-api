package domain_test

import (
	"slices"
	"testing"

	"github.com/gabrielparanhosdev/insurance-quote-api/internal/domain"
	"github.com/gabrielparanhosdev/insurance-quote-api/internal/domain/domaintest"
)

func TestActiveCatalogRule(t *testing.T) {
	t.Run("active product and offer", func(t *testing.T) {
		quote, product, offer := domaintest.ValidScenario()
		violations := domain.ActiveCatalogRule{}.Check(quote, product, offer)

		if len(violations) != 0 {
			t.Fatalf("expected no violations, got %v", violations)
		}
	})

	t.Run("inactive product", func(t *testing.T) {
		quote, product, offer := domaintest.ValidScenario()
		product.Active = false
		violations := domain.ActiveCatalogRule{}.Check(quote, product, offer)

		want := []domain.Violation{
			{Field: domain.FieldProductID, Message: domain.MsgProductInactive, Value: quote.ProductID},
		}
		if !slices.Equal(violations, want) {
			t.Fatalf("expected %v, got %v", want, violations)
		}
	})

	t.Run("inactive offer", func(t *testing.T) {
		quote, product, offer := domaintest.ValidScenario()
		offer.Active = false
		violations := domain.ActiveCatalogRule{}.Check(quote, product, offer)

		want := []domain.Violation{
			{Field: domain.FieldOfferID, Message: domain.MsgOfferInactive, Value: quote.OfferID},
		}
		if !slices.Equal(violations, want) {
			t.Fatalf("expected %v, got %v", want, violations)
		}
	})

	t.Run("both inactive", func(t *testing.T) {
		quote, product, offer := domaintest.ValidScenario()
		product.Active = false
		offer.Active = false
		violations := domain.ActiveCatalogRule{}.Check(quote, product, offer)

		want := []domain.Violation{
			{Field: domain.FieldProductID, Message: domain.MsgProductInactive, Value: quote.ProductID},
			{Field: domain.FieldOfferID, Message: domain.MsgOfferInactive, Value: quote.OfferID},
		}
		if !slices.Equal(violations, want) {
			t.Fatalf("expected %v, got %v", want, violations)
		}
	})
}

func TestOfferBelongsToProductRule(t *testing.T) {
	t.Run("offer belongs to product", func(t *testing.T) {
		quote, product, offer := domaintest.ValidScenario()
		violations := domain.OfferBelongsToProductRule{}.Check(quote, product, offer)

		if len(violations) != 0 {
			t.Fatalf("expected no violations, got %v", violations)
		}
	})

	t.Run("offer points to another product", func(t *testing.T) {
		quote, product, offer := domaintest.ValidScenario()
		offer.ProductID = "another_product"
		violations := domain.OfferBelongsToProductRule{}.Check(quote, product, offer)

		want := []domain.Violation{
			{Field: domain.FieldOfferID, Message: domain.MsgOfferNotInProduct, Value: quote.OfferID},
		}
		if !slices.Equal(violations, want) {
			t.Fatalf("expected %v, got %v", want, violations)
		}
	})

	t.Run("product does not list the offer", func(t *testing.T) {
		quote, product, offer := domaintest.ValidScenario()
		product.Offers = []string{"another_offer"}
		violations := domain.OfferBelongsToProductRule{}.Check(quote, product, offer)

		want := []domain.Violation{
			{Field: domain.FieldOfferID, Message: domain.MsgOfferNotInProduct, Value: quote.OfferID},
		}
		if !slices.Equal(violations, want) {
			t.Fatalf("expected %v, got %v", want, violations)
		}
	})
}

func TestCoveragesRule(t *testing.T) {
	t.Run("coverages within offer", func(t *testing.T) {
		quote, product, offer := domaintest.ValidScenario()
		violations := domain.CoveragesRule{}.Check(quote, product, offer)

		if len(violations) != 0 {
			t.Fatalf("expected no violations, got %v", violations)
		}
	})

	t.Run("coverage not offered", func(t *testing.T) {
		quote, product, offer := domaintest.ValidScenario()
		quote.Coverages["Vendaval"] = domain.MoneyFromFloat(1000)
		violations := domain.CoveragesRule{}.Check(quote, product, offer)

		want := []domain.Violation{
			{Field: domain.FieldCoverages, Message: domain.MsgCoverageNotOffered, Value: "Vendaval"},
		}
		if !slices.Equal(violations, want) {
			t.Fatalf("expected %v, got %v", want, violations)
		}
	})

	t.Run("coverage exceed maximum", func(t *testing.T) {
		quote, product, offer := domaintest.ValidScenario()
		quote.Coverages["Incêndio"] = domain.MoneyFromFloat(600000)
		violations := domain.CoveragesRule{}.Check(quote, product, offer)

		want := []domain.Violation{
			{Field: domain.FieldCoverages, Message: domain.MsgCoverageExceedsMaximum, Value: "Incêndio"},
		}
		if !slices.Equal(violations, want) {
			t.Fatalf("expected %v, got %v", want, violations)
		}
	})

	t.Run("coverage at maximum", func(t *testing.T) {
		quote, product, offer := domaintest.ValidScenario()
		quote.Coverages["Incêndio"] = domain.MoneyFromFloat(500000)
		violations := domain.CoveragesRule{}.Check(quote, product, offer)

		if len(violations) != 0 {
			t.Fatalf("expected no violations, got %v", violations)
		}
	})

	t.Run("violations sorted by coverage name", func(t *testing.T) {
		quote, product, offer := domaintest.ValidScenario()
		quote.Coverages["Vendaval"] = domain.MoneyFromFloat(1000)
		quote.Coverages["Alagamento"] = domain.MoneyFromFloat(1000)
		quote.Coverages["Incêndio"] = domain.MoneyFromFloat(600000)

		want := []domain.Violation{
			{Field: domain.FieldCoverages, Message: domain.MsgCoverageNotOffered, Value: "Alagamento"},
			{Field: domain.FieldCoverages, Message: domain.MsgCoverageExceedsMaximum, Value: "Incêndio"},
			{Field: domain.FieldCoverages, Message: domain.MsgCoverageNotOffered, Value: "Vendaval"},
		}
		for range 20 {
			violations := domain.CoveragesRule{}.Check(quote, product, offer)
			if !slices.Equal(violations, want) {
				t.Fatalf("expected %v, got %v", want, violations)
			}
		}
	})
}

func TestAssistancesRule(t *testing.T) {
	t.Run("assistances within offer", func(t *testing.T) {
		quote, product, offer := domaintest.ValidScenario()
		violations := domain.AssistancesRule{}.Check(quote, product, offer)

		if len(violations) != 0 {
			t.Fatalf("expected no violations, got %v", violations)
		}
	})

	t.Run("assistance not offered", func(t *testing.T) {
		quote, product, offer := domaintest.ValidScenario()
		quote.Assistances = append(quote.Assistances, "Assistência Médica")
		violations := domain.AssistancesRule{}.Check(quote, product, offer)

		want := []domain.Violation{
			{Field: domain.FieldAssistances, Message: domain.MsgAssistanceNotOffered, Value: "Assistência Médica"},
		}

		if !slices.Equal(violations, want) {
			t.Fatalf("expected %v, got %v", want, violations)
		}
	})
}

func TestPremiumRangeRule(t *testing.T) {
	t.Run("premium within range", func(t *testing.T) {
		quote, product, offer := domaintest.ValidScenario()
		violations := domain.PremiumRangeRule{}.Check(quote, product, offer)

		if len(violations) != 0 {
			t.Fatalf("expected no violations, got %v", violations)
		}
	})

	t.Run("premium below minimum", func(t *testing.T) {
		quote, product, offer := domaintest.ValidScenario()
		quote.TotalMonthlyPremiumAmount = domain.MoneyFromFloat(49.99)
		violations := domain.PremiumRangeRule{}.Check(quote, product, offer)

		want := []domain.Violation{
			{Field: domain.FieldTotalMonthlyPremiumAmount, Message: domain.MsgPremiumBelowMinimum, Value: "49.99"},
		}

		if !slices.Equal(violations, want) {
			t.Fatalf("expected %v, got %v", want, violations)
		}
	})

	t.Run("premium above maximum", func(t *testing.T) {
		quote, product, offer := domaintest.ValidScenario()
		quote.TotalMonthlyPremiumAmount = domain.MoneyFromFloat(100.75)
		violations := domain.PremiumRangeRule{}.Check(quote, product, offer)

		want := []domain.Violation{
			{Field: domain.FieldTotalMonthlyPremiumAmount, Message: domain.MsgPremiumAboveMaximum, Value: "100.75"},
		}

		if !slices.Equal(violations, want) {
			t.Fatalf("expected %v, got %v", want, violations)
		}
	})

	t.Run("premium at minimum", func(t *testing.T) {
		quote, product, offer := domaintest.ValidScenario()
		quote.TotalMonthlyPremiumAmount = domain.MoneyFromFloat(50.00)
		violations := domain.PremiumRangeRule{}.Check(quote, product, offer)

		if len(violations) != 0 {
			t.Fatalf("expected no violations, got %v", violations)
		}
	})

	t.Run("premium at maximum", func(t *testing.T) {
		quote, product, offer := domaintest.ValidScenario()
		quote.TotalMonthlyPremiumAmount = domain.MoneyFromFloat(100.74)
		violations := domain.PremiumRangeRule{}.Check(quote, product, offer)

		if len(violations) != 0 {
			t.Fatalf("expected no violations, got %v", violations)
		}
	})
}

func TestCoverageTotalRule(t *testing.T) {
	t.Run("total matches coverages", func(t *testing.T) {
		quote, product, offer := domaintest.ValidScenario()
		violations := domain.CoverageTotalRule{}.Check(quote, product, offer)

		if len(violations) != 0 {
			t.Fatalf("expected no violations, got %v", violations)
		}
	})

	t.Run("total above sum", func(t *testing.T) {
		quote, product, offer := domaintest.ValidScenario()
		quote.TotalCoverageAmount = domain.MoneyFromFloat(825000.01)
		violations := domain.CoverageTotalRule{}.Check(quote, product, offer)

		want := []domain.Violation{
			{Field: domain.FieldTotalCoverageAmount, Message: domain.MsgCoverageTotalMismatch, Value: "825000.01"},
		}
		if !slices.Equal(violations, want) {
			t.Fatalf("expected %v, got %v", want, violations)
		}
	})

	t.Run("total below sum", func(t *testing.T) {
		quote, product, offer := domaintest.ValidScenario()
		quote.TotalCoverageAmount = domain.MoneyFromFloat(824999.99)
		violations := domain.CoverageTotalRule{}.Check(quote, product, offer)

		want := []domain.Violation{
			{Field: domain.FieldTotalCoverageAmount, Message: domain.MsgCoverageTotalMismatch, Value: "824999.99"},
		}
		if !slices.Equal(violations, want) {
			t.Fatalf("expected %v, got %v", want, violations)
		}
	})

	t.Run("coverage added without updating total", func(t *testing.T) {
		quote, product, offer := domaintest.ValidScenario()
		quote.Coverages["Roubo"] = domain.MoneyFromFloat(50000)
		violations := domain.CoverageTotalRule{}.Check(quote, product, offer)

		want := []domain.Violation{
			{Field: domain.FieldTotalCoverageAmount, Message: domain.MsgCoverageTotalMismatch, Value: "825000.00"},
		}
		if !slices.Equal(violations, want) {
			t.Fatalf("expected %v, got %v", want, violations)
		}
	})
}

func TestCoverageAmountRule(t *testing.T) {
	t.Run("positive coverages", func(t *testing.T) {
		quote, product, offer := domaintest.ValidScenario()
		violations := domain.CoverageAmountRule{}.Check(quote, product, offer)

		if len(violations) != 0 {
			t.Fatalf("expected no violations, got %v", violations)
		}
	})

	t.Run("no coverages", func(t *testing.T) {
		quote, product, offer := domaintest.ValidScenario()
		quote.Coverages = map[string]domain.Money{}
		violations := domain.CoverageAmountRule{}.Check(quote, product, offer)

		want := []domain.Violation{
			{Field: domain.FieldCoverages, Message: domain.MsgCoverageRequired},
		}
		if !slices.Equal(violations, want) {
			t.Fatalf("expected %v, got %v", want, violations)
		}
	})

	t.Run("zero and negative amounts", func(t *testing.T) {
		quote, product, offer := domaintest.ValidScenario()
		quote.Coverages["Incêndio"] = domain.MoneyFromFloat(-1000)
		quote.Coverages["Desastres naturais"] = 0

		want := []domain.Violation{
			{Field: domain.FieldCoverages, Message: domain.MsgCoverageAmountNotPositive, Value: "Desastres naturais"},
			{Field: domain.FieldCoverages, Message: domain.MsgCoverageAmountNotPositive, Value: "Incêndio"},
		}
		for range 20 {
			violations := domain.CoverageAmountRule{}.Check(quote, product, offer)
			if !slices.Equal(violations, want) {
				t.Fatalf("expected %v, got %v", want, violations)
			}
		}
	})
}
