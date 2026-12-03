package memory

import (
	"context"
	"sync"
	"time"

	"github.com/gabrielparanhosdev/insurance-quote-api/internal/domain"
)

type QuoteRepository struct {
	mu     sync.RWMutex
	quotes map[int64]domain.Quote
	lastID int64
}

func NewQuoteRepository() *QuoteRepository {
	return &QuoteRepository{quotes: make(map[int64]domain.Quote)}
}

func (r *QuoteRepository) Save(_ context.Context, quote domain.Quote) (domain.Quote, error) {
	r.mu.Lock()
	defer r.mu.Unlock()

	r.lastID++
	now := time.Now().UTC()
	quote.ID = r.lastID
	quote.CreatedAt = now
	quote.UpdatedAt = now
	r.quotes[quote.ID] = quote
	return quote, nil
}

func (r *QuoteRepository) FindByID(_ context.Context, id int64) (domain.Quote, error) {
	r.mu.RLock()
	defer r.mu.RUnlock()

	quote, ok := r.quotes[id]
	if !ok {
		return domain.Quote{}, domain.ErrQuoteNotFound
	}
	return quote, nil
}
