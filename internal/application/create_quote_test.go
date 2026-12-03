package application_test

import (
	"context"
	"testing"

	"github.com/gabrielparanhosdev/insurance-quote-api/internal/application"
	"github.com/gabrielparanhosdev/insurance-quote-api/internal/domain"
	"github.com/gabrielparanhosdev/insurance-quote-api/internal/domain/domaintest"
)

type fakeCatalog struct {
	product domain.Product
	offer   domain.Offer
}

func (f *fakeCatalog) GetProduct(_ context.Context, _ string) (domain.Product, error) {
	return f.product, nil
}

func (f *fakeCatalog) GetOffer(_ context.Context, _ string) (domain.Offer, error) {
	return f.offer, nil
}

type fakeRepository struct {
	saved []domain.Quote
}

func (f *fakeRepository) Save(_ context.Context, quote domain.Quote) (domain.Quote, error) {
	quote.ID = int64(len(f.saved) + 1)
	f.saved = append(f.saved, quote)
	return quote, nil
}

type fakePublisher struct {
	published []domain.Quote
}

func (f *fakePublisher) PublishQuoteReceived(_ context.Context, quote domain.Quote) error {
	f.published = append(f.published, quote)
	return nil
}

func TestCreateQuote(t *testing.T) {
	quote, product, offer := domaintest.ValidScenario()
	catalog := &fakeCatalog{product: product, offer: offer}
	repository := &fakeRepository{}
	publisher := &fakePublisher{}
	useCase := application.NewCreateQuote(catalog, repository, publisher)

	created, err := useCase.Execute(context.Background(), quote)

	if err != nil {
		t.Fatalf("expected nil, got %v", err)
	}
	if created.ID != 1 {
		t.Fatalf("expected ID 1, got %d", created.ID)
	}
	if len(repository.saved) != 1 {
		t.Fatalf("expected 1 saved quote, got %d", len(repository.saved))
	}
	if len(publisher.published) != 1 || publisher.published[0].ID != created.ID {
		t.Fatalf("expected published quote with ID %d, got %v", created.ID, publisher.published)
	}
}
