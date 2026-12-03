package application

import (
	"context"
	"fmt"

	"github.com/gabrielparanhosdev/insurance-quote-api/internal/domain"
)

type GetQuote struct {
	repository QuoteRepository
}

func NewGetQuote(repository QuoteRepository) *GetQuote {
	return &GetQuote{repository: repository}
}

func (uc *GetQuote) Execute(ctx context.Context, id int64) (domain.Quote, error) {
	quote, err := uc.repository.FindByID(ctx, id)
	if err != nil {
		return domain.Quote{}, fmt.Errorf("find quote %d: %w", id, err)
	}
	return quote, nil
}
