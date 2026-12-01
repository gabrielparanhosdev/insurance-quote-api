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
