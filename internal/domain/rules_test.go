package domain_test

import (
	"slices"
	"testing"

	"github.com/gabrielparanhosdev/insurance-quote-api/internal/domain"
)

func TestActiveCatalogRule(t *testing.T) {
	t.Run("active product and offer", func(t *testing.T) {
		q, p, o := validScenario()
		violations := domain.ActiveCatalogRule{}.Check(q, p, o)

		if len(violations) != 0 {
			t.Fatalf("expected no violations, got %v", violations)
		}
	})

	t.Run("inactive product", func(t *testing.T) {
		q, p, o := validScenario()
		p.Active = false
		violations := domain.ActiveCatalogRule{}.Check(q, p, o)

		want := []domain.Violation{
			{Field: "product_id", Message: "product is inactive", Value: q.ProductID},
		}
		if !slices.Equal(violations, want) {
			t.Fatalf("expected %v, got %v", want, violations)
		}
	})

	t.Run("inactive offer", func(t *testing.T) {
		q, p, o := validScenario()
		o.Active = false
		violations := domain.ActiveCatalogRule{}.Check(q, p, o)

		want := []domain.Violation{
			{Field: "offer_id", Message: "offer is inactive", Value: q.OfferID},
		}
		if !slices.Equal(violations, want) {
			t.Fatalf("expected %v, got %v", want, violations)
		}
	})

	t.Run("both inactive", func(t *testing.T) {
		q, p, o := validScenario()
		p.Active = false
		o.Active = false
		violations := domain.ActiveCatalogRule{}.Check(q, p, o)

		want := []domain.Violation{
			{Field: "product_id", Message: "product is inactive", Value: q.ProductID},
			{Field: "offer_id", Message: "offer is inactive", Value: q.OfferID},
		}
		if !slices.Equal(violations, want) {
			t.Fatalf("expected %v, got %v", want, violations)
		}
	})
}

func TestOfferBelongsToProductRule(t *testing.T) {
	t.Run("offer belongs to product", func(t *testing.T) {
		q, p, o := validScenario()
		violations := domain.OfferBelongsToProductRule{}.Check(q, p, o)

		if len(violations) != 0 {
			t.Fatalf("expected no violations, got %v", violations)
		}
	})

	t.Run("offer points to another product", func(t *testing.T) {
		q, p, o := validScenario()
		o.ProductID = "another_product"
		violations := domain.OfferBelongsToProductRule{}.Check(q, p, o)

		want := []domain.Violation{
			{Field: "offer_id", Message: "offer does not belong to product", Value: q.OfferID},
		}
		if !slices.Equal(violations, want) {
			t.Fatalf("expected %v, got %v", want, violations)
		}
	})

	t.Run("product does not list the offer", func(t *testing.T) {
		q, p, o := validScenario()
		p.Offers = []string{"another_offer"}
		violations := domain.OfferBelongsToProductRule{}.Check(q, p, o)

		want := []domain.Violation{
			{Field: "offer_id", Message: "offer does not belong to product", Value: q.OfferID},
		}
		if !slices.Equal(violations, want) {
			t.Fatalf("expected %v, got %v", want, violations)
		}
	})
}

func TestCoveragesRule(t *testing.T) {
	t.Run("coverages within offer", func(t *testing.T) {
		q, p, o := validScenario()
		violations := domain.CoveragesRule{}.Check(q, p, o)

		if len(violations) != 0 {
			t.Fatalf("expected no violations, got %v", violations)
		}
	})

	t.Run("coverage not offered", func(t *testing.T) {
		q, p, o := validScenario()
		q.Coverages["Vendaval"] = domain.MoneyFromFloat(1000)
		violations := domain.CoveragesRule{}.Check(q, p, o)

		want := []domain.Violation{
			{Field: "coverages", Message: "coverage not offered", Value: "Vendaval"},
		}
		if !slices.Equal(violations, want) {
			t.Fatalf("expected %v, got %v", want, violations)
		}
	})

	t.Run("coverage exceed maximum", func(t *testing.T) {
		q, p, o := validScenario()
		q.Coverages["Incêndio"] = domain.MoneyFromFloat(600000)
		violations := domain.CoveragesRule{}.Check(q, p, o)

		want := []domain.Violation{
			{Field: "coverages", Message: "coverage exceeds maximum", Value: "Incêndio"},
		}
		if !slices.Equal(violations, want) {
			t.Fatalf("expected %v, got %v", want, violations)
		}
	})

	t.Run("coverage at maximum", func(t *testing.T) {
		q, p, o := validScenario()
		q.Coverages["Incêndio"] = domain.MoneyFromFloat(500000)
		violations := domain.CoveragesRule{}.Check(q, p, o)

		if len(violations) != 0 {
			t.Fatalf("expected no violations, got %v", violations)
		}
	})
}

func TestAssistancesRule(t *testing.T) {
	t.Run("assistances within offer", func(t *testing.T) {
		q, p, o := validScenario()
		violations := domain.AssistancesRule{}.Check(q, p, o)

		if len(violations) != 0 {
			t.Fatalf("expected no violations, got %v", violations)
		}
	})

	t.Run("assistance not offered", func(t *testing.T) {
		q, p, o := validScenario()
		q.Assistances = append(q.Assistances, "Assistência Médica")
		violations := domain.AssistancesRule{}.Check(q, p, o)

		want := []domain.Violation{
			{Field: "assistances", Message: "assistance not offered", Value: "Assistência Médica"},
		}
		if !slices.Equal(violations, want) {
			t.Fatalf("expected %v, got %v", want, violations)
		}
	})
}
