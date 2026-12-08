package application

import (
	"context"
	"log/slog"
	"time"

	"github.com/gabrielparanhosdev/insurance-quote-api/internal/observability"
)

type OutboxRelay struct {
	outbox    Outbox
	publisher EventPublisher
	interval  time.Duration
	batchSize int
	logger    *slog.Logger
}

func NewOutboxRelay(outbox Outbox, publisher EventPublisher, interval time.Duration, batchSize int, logger *slog.Logger) *OutboxRelay {
	return &OutboxRelay{outbox: outbox, publisher: publisher, interval: interval, batchSize: batchSize, logger: logger}
}

func (r *OutboxRelay) Run(ctx context.Context) {
	ticker := time.NewTicker(r.interval)
	defer ticker.Stop()

	for {
		r.drain(ctx)
		select {
		case <-ctx.Done():
			return
		case <-ticker.C:
		}
	}
}

func (r *OutboxRelay) drain(ctx context.Context) {
	for {
		relayed, err := r.outbox.RelayQuoteReceived(ctx, r.batchSize, r.publisher.PublishQuoteReceived)
		if err != nil {
			if ctx.Err() == nil {
				r.logger.ErrorContext(ctx, "relay outbox failed", observability.MsgID("outbox.relay_failed"), "relayed", relayed, "error", err)
			}
			return
		}
		if relayed < r.batchSize {
			return
		}
	}
}
