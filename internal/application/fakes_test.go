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
	published []domain.QuoteReceived
	err       error
	block     bool
}

func (f *fakePublisher) PublishQuoteReceived(ctx context.Context, event domain.QuoteReceived) error {
	if f.block {
		<-ctx.Done()
		return ctx.Err()
	}
	if f.err != nil {
		return f.err
	}
	f.published = append(f.published, event)
	return nil
}

type fakeOutbox struct {
	pending []domain.QuoteReceived
	limits  []int
	err     error
}

func (f *fakeOutbox) RelayQuoteReceived(ctx context.Context, limit int, publish func(context.Context, domain.QuoteReceived) error) (int, error) {
	f.limits = append(f.limits, limit)
	if f.err != nil {
		return 0, f.err
	}
	relayed := 0
	for relayed < limit && relayed < len(f.pending) {
		if err := publish(ctx, f.pending[relayed]); err != nil {
			f.pending = f.pending[relayed:]
			return relayed, err
		}
		relayed++
	}
	f.pending = f.pending[relayed:]
	return relayed, nil
}

type attachment struct {
	quoteID  int64
	policyID int64
}

type fakePolicyAttacher struct {
	attached []attachment
	err      error
}

func (f *fakePolicyAttacher) AttachPolicy(_ context.Context, quoteID, policyID int64) error {
	if f.err != nil {
		return f.err
	}
	f.attached = append(f.attached, attachment{quoteID: quoteID, policyID: policyID})
	return nil
}
