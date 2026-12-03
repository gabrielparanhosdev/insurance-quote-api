package application

import (
	"context"

	"github.com/gabrielparanhosdev/insurance-quote-api/internal/domain"
)

type Catalog interface {
	GetProduct(ctx context.Context, id string) (domain.Product, error)
	GetOffer(ctx context.Context, id string) (domain.Offer, error)
}

type QuoteRepository interface {
	Save(ctx context.Context, quote domain.Quote) (domain.Quote, error)
	FindByID(ctx context.Context, id int64) (domain.Quote, error)
}

type EventPublisher interface {
	PublishQuoteReceived(ctx context.Context, quote domain.Quote) error
}
