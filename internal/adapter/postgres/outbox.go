package postgres

import (
	"context"
	"fmt"

	"github.com/jackc/pgx/v5"
	"github.com/jackc/pgx/v5/pgxpool"

	"github.com/gabrielparanhosdev/insurance-quote-api/internal/domain"
)

const (
	selectPendingEvents = `
		SELECT o.id::text, o.occurred_at, ` + quoteColumns + `
		FROM outbox o
		CROSS JOIN LATERAL jsonb_populate_record(NULL::quotes, o.payload) q
		WHERE o.event_type = $1
		ORDER BY o.id
		LIMIT $2
		FOR UPDATE OF o SKIP LOCKED`

	deleteEvent = `DELETE FROM outbox WHERE id = $1`
)

type Outbox struct {
	pool *pgxpool.Pool
}

func NewOutbox(pool *pgxpool.Pool) *Outbox {
	return &Outbox{pool: pool}
}

func (o *Outbox) RelayQuoteReceived(ctx context.Context, limit int, publish func(context.Context, domain.QuoteReceived) error) (int, error) {
	tx, err := o.pool.Begin(ctx)
	if err != nil {
		return 0, fmt.Errorf("begin relay: %w", err)
	}
	defer tx.Rollback(context.WithoutCancel(ctx))

	rows, _ := tx.Query(ctx, selectPendingEvents, quoteReceived, limit)
	events, err := pgx.CollectRows(rows, scanQuoteReceived)
	if err != nil {
		return 0, fmt.Errorf("select pending events: %w", err)
	}

	relayed := 0
	var publishErr error
	for _, event := range events {
		if publishErr = publish(ctx, event); publishErr != nil {
			publishErr = fmt.Errorf("publish event %s: %w", event.ID, publishErr)
			break
		}
		if _, err := tx.Exec(ctx, deleteEvent, event.ID); err != nil {
			return 0, fmt.Errorf("delete event %s: %w", event.ID, err)
		}
		relayed++
	}

	if err := tx.Commit(ctx); err != nil {
		return 0, fmt.Errorf("commit relay: %w", err)
	}
	return relayed, publishErr
}

func scanQuoteReceived(row pgx.CollectableRow) (domain.QuoteReceived, error) {
	var event domain.QuoteReceived
	quote, err := scanQuote(row, &event.ID, &event.OccurredAt)
	event.Quote = quote
	event.OccurredAt = event.OccurredAt.UTC()
	return event, err
}
