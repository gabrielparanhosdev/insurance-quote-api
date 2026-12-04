package application

import (
	"context"
	"errors"
	"fmt"

	"github.com/gabrielparanhosdev/insurance-quote-api/internal/domain"
)

type CreateQuote struct {
	catalog    Catalog
	repository QuoteRepository
	publisher  EventPublisher
}

func NewCreateQuote(catalog Catalog, repository QuoteRepository, publisher EventPublisher) *CreateQuote {
	return &CreateQuote{catalog: catalog, repository: repository, publisher: publisher}
}

func (uc *CreateQuote) Execute(ctx context.Context, quote domain.Quote) (domain.Quote, error) {
	product, err := uc.catalog.GetProduct(ctx, quote.ProductID)
	if errors.Is(err, domain.ErrProductNotFound) {
		return domain.Quote{}, notFoundViolation(domain.FieldProductID, domain.MsgProductNotFound, quote.ProductID)
	}
	if err != nil {
		return domain.Quote{}, fmt.Errorf("get product: %w", err)
	}

	offer, err := uc.catalog.GetOffer(ctx, quote.OfferID)
	if errors.Is(err, domain.ErrOfferNotFound) {
		return domain.Quote{}, notFoundViolation(domain.FieldOfferID, domain.MsgOfferNotFound, quote.OfferID)
	}
	if err != nil {
		return domain.Quote{}, fmt.Errorf("get offer: %w", err)
	}

	if err := domain.ValidateQuote(quote, product, offer, domain.DefaultQuoteRules()); err != nil {
		return domain.Quote{}, err
	}

	saved, err := uc.repository.Save(ctx, quote)
	if err != nil {
		return domain.Quote{}, fmt.Errorf("save quote: %w", err)
	}

	if err := uc.publisher.PublishQuoteReceived(ctx, saved); err != nil {
		return domain.Quote{}, fmt.Errorf("publish quote received: %w", err)
	}

	return saved, nil
}

func notFoundViolation(field, message, value string) error {
	return &domain.ValidationError{Violations: []domain.Violation{{Field: field, Message: message, Value: value}}}
}
