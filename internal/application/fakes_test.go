package application_test

import (
	"context"
	"errors"

	"github.com/gabrielparanhosdev/insurance-quote-api/internal/domain"
)

var errInfra = errors.New("infra failure")

type fakeCatalog struct {
	product    domain.Product
	offer      domain.Offer
	productErr error
	offerErr   error
}

func (f *fakeCatalog) GetProduct(_ context.Context, _ string) (domain.Product, error) {
	return f.product, f.productErr
}

func (f *fakeCatalog) GetOffer(_ context.Context, _ string) (domain.Offer, error) {
	return f.offer, f.offerErr
}

type fakeRepository struct {
	saved []domain.Quote
	err   error
}

func (f *fakeRepository) FindByID(_ context.Context, id int64) (domain.Quote, error) {
	if f.err != nil {
		return domain.Quote{}, f.err
	}
	for _, quote := range f.saved {
		if quote.ID == id {
			return quote, nil
		}
	}
	return domain.Quote{}, domain.ErrQuoteNotFound
}

func (f *fakeRepository) Save(_ context.Context, quote domain.Quote) (domain.Quote, error) {
	if f.err != nil {
		return domain.Quote{}, f.err
	}
	quote.ID = int64(len(f.saved) + 1)
	f.saved = append(f.saved, quote)
	return quote, nil
}

type fakePublisher struct {
	published []domain.Quote
	err       error
}

func (f *fakePublisher) PublishQuoteReceived(_ context.Context, quote domain.Quote) error {
	if f.err != nil {
		return f.err
	}
	f.published = append(f.published, quote)
	return nil
}
