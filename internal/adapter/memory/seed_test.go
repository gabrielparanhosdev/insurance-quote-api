package memory_test

import (
	"context"
	"testing"

	"github.com/gabrielparanhosdev/insurance-quote-api/internal/adapter/memory"
	"github.com/gabrielparanhosdev/insurance-quote-api/internal/domain"
	"github.com/gabrielparanhosdev/insurance-quote-api/internal/domain/domaintest"
)

func TestSeedCatalogAcceptsPDFQuote(t *testing.T) {
	ctx := context.Background()
	catalog := memory.SeedCatalog()
	quote, _, _ := domaintest.ValidScenario()

	product, err := catalog.GetProduct(ctx, quote.ProductID)
	if err != nil {
		t.Fatalf("get product: %v", err)
	}
	offer, err := catalog.GetOffer(ctx, quote.OfferID)
	if err != nil {
		t.Fatalf("get offer: %v", err)
	}

	if err := domain.ValidateQuote(quote, product, offer, domain.DefaultQuoteRules()); err != nil {
		t.Fatalf("expected PDF quote to be valid against seed, got %v", err)
	}
}
