package memory_test

import (
	"context"
	"errors"
	"testing"

	"github.com/gabrielparanhosdev/insurance-quote-api/internal/adapter/memory"
	"github.com/gabrielparanhosdev/insurance-quote-api/internal/domain"
	"github.com/gabrielparanhosdev/insurance-quote-api/internal/domain/domaintest"
)

func TestCatalog(t *testing.T) {
	ctx := context.Background()
	_, product, offer := domaintest.ValidScenario()
	catalog := memory.NewCatalog([]domain.Product{product}, []domain.Offer{offer})

	t.Run("known product", func(t *testing.T) {
		found, err := catalog.GetProduct(ctx, product.ID)

		if err != nil || found.ID != product.ID {
			t.Fatalf("expected product %s, got %+v %v", product.ID, found, err)
		}
	})

	t.Run("known offer", func(t *testing.T) {
		found, err := catalog.GetOffer(ctx, offer.ID)

		if err != nil || found.ID != offer.ID {
			t.Fatalf("expected offer %s, got %+v %v", offer.ID, found, err)
		}
	})

	t.Run("unknown product", func(t *testing.T) {
		_, err := catalog.GetProduct(ctx, "missing")

		if !errors.Is(err, domain.ErrProductNotFound) {
			t.Fatalf("expected ErrProductNotFound, got %v", err)
		}
	})

	t.Run("unknown offer", func(t *testing.T) {
		_, err := catalog.GetOffer(ctx, "missing")

		if !errors.Is(err, domain.ErrOfferNotFound) {
			t.Fatalf("expected ErrOfferNotFound, got %v", err)
		}
	})
}
