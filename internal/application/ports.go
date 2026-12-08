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

type PolicyAttacher interface {
	AttachPolicy(ctx context.Context, quoteID, policyID int64) error
}

type EventPublisher interface {
	PublishQuoteReceived(ctx context.Context, event domain.QuoteReceived) error
}

type Outbox interface {
	RelayQuoteReceived(ctx context.Context, limit int, publish func(context.Context, domain.QuoteReceived) error) (int, error)
}
