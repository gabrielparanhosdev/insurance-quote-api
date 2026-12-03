package memory

import (
	"context"
	"log/slog"

	"github.com/gabrielparanhosdev/insurance-quote-api/internal/domain"
)

type LogPublisher struct {
	logger *slog.Logger
}

func NewLogPublisher(logger *slog.Logger) *LogPublisher {
	return &LogPublisher{logger: logger}
}

func (p *LogPublisher) PublishQuoteReceived(ctx context.Context, quote domain.Quote) error {
	p.logger.InfoContext(ctx, "event published", "event", "quote.received", "quote_id", quote.ID)
	return nil
}
