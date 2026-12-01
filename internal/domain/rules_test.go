package domain_test

import (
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

		if len(violations) != 1 || violations[0].Field != "product_id" {
			t.Fatalf("expected product_id violation, got %v", violations)
		}
	})

	t.Run("inactive offer", func(t *testing.T) {
		q, p, o := validScenario()
		o.Active = false
		violations := domain.ActiveCatalogRule{}.Check(q, p, o)

		if len(violations) != 1 || violations[0].Field != "offer_id" {
			t.Fatalf("expected offer_id violation, got %v", violations)
		}
	})

	t.Run("both inactive", func(t *testing.T) {
		q, p, o := validScenario()
		p.Active = false
		o.Active = false
		violations := domain.ActiveCatalogRule{}.Check(q, p, o)

		if len(violations) != 2 {
			t.Fatalf("expected 2 violations, got %v", violations)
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

		if len(violations) != 1 || violations[0].Field != "offer_id" {
			t.Fatalf("expected offer_id violation, got %v", violations)
		}
	})

	t.Run("product does not list the offer", func(t *testing.T) {
		q, p, o := validScenario()
		p.Offers = []string{"another_offer"}
		violations := domain.OfferBelongsToProductRule{}.Check(q, p, o)

		if len(violations) != 1 || violations[0].Field != "offer_id" {
			t.Fatalf("expected offer_id violation, got %v", violations)
		}
	})
}
