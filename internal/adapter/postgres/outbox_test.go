package postgres_test

import (
	"context"
	"errors"
	"fmt"
	"reflect"
	"testing"
	"time"

	"github.com/jackc/pgx/v5/pgxpool"
	"go.opentelemetry.io/otel"
	"go.opentelemetry.io/otel/trace"

	"github.com/gabrielparanhosdev/insurance-quote-api/internal/adapter/postgres"
	"github.com/gabrielparanhosdev/insurance-quote-api/internal/domain"
	"github.com/gabrielparanhosdev/insurance-quote-api/internal/domain/domaintest"
	"github.com/gabrielparanhosdev/insurance-quote-api/internal/testsupport"
)

var errBrokerDown = errors.New("broker down")

func pendingIDs(t *testing.T, pool *pgxpool.Pool) []int64 {
	t.Helper()
	rows, err := pool.Query(context.Background(), "SELECT aggregate_id FROM outbox ORDER BY id")
	if err != nil {
		t.Fatalf("read outbox: %v", err)
	}
	var ids []int64
	for rows.Next() {
		var id int64
		_ = rows.Scan(&id)
		ids = append(ids, id)
	}
	return ids
}

func aggregateIDs(events []domain.QuoteReceived) []int64 {
	ids := make([]int64, 0, len(events))
	for _, event := range events {
		ids = append(ids, event.Quote.ID)
	}
	return ids
}

func collect(events *[]domain.QuoteReceived) func(context.Context, domain.QuoteReceived) error {
	return func(_ context.Context, event domain.QuoteReceived) error {
		*events = append(*events, event)
		return nil
	}
}

func TestOutbox(t *testing.T) {
	pool := startDatabase(t)
	repository := postgres.NewQuoteRepository(pool)
	outbox := postgres.NewOutbox(pool)
	ctx := context.Background()

	save := func(t *testing.T, count int) []int64 {
		t.Helper()
		if _, err := pool.Exec(ctx, "TRUNCATE outbox"); err != nil {
			t.Fatalf("clear outbox: %v", err)
		}
		ids := make([]int64, 0, count)
		for range count {
			quote, _, _ := domaintest.ValidScenario()
			saved, err := repository.Save(ctx, quote)
			if err != nil {
				t.Fatalf("save: %v", err)
			}
			ids = append(ids, saved.ID)
		}
		return ids
	}

	t.Run("delivers the event with the quote snapshot", func(t *testing.T) {
		ids := save(t, 1)
		var eventID string
		_ = pool.QueryRow(ctx, "SELECT id::text FROM outbox").Scan(&eventID)
		stored, _ := repository.FindByID(ctx, ids[0])
		var events []domain.QuoteReceived

		relayed, err := outbox.RelayQuoteReceived(ctx, 10, collect(&events))

		if err != nil || relayed != 1 || len(events) != 1 {
			t.Fatalf("expected one relayed event, got %d and %d events (%v)", relayed, len(events), err)
		}
		event := events[0]
		if event.ID != eventID || !event.OccurredAt.Equal(stored.CreatedAt) || event.OccurredAt.Location() != time.UTC {
			t.Fatalf("expected event %s at %v in UTC, got %s at %v", eventID, stored.CreatedAt, event.ID, event.OccurredAt)
		}
		if !reflect.DeepEqual(event.Quote, stored) {
			t.Fatalf("expected snapshot %+v, got %+v", stored, event.Quote)
		}
		if pending := pendingIDs(t, pool); len(pending) != 0 {
			t.Fatalf("expected empty outbox, got %v", pending)
		}
	})

	t.Run("hands each event the trace that recorded it", func(t *testing.T) {
		testsupport.RecordSpans(t)
		if _, err := pool.Exec(ctx, "TRUNCATE outbox"); err != nil {
			t.Fatalf("clear outbox: %v", err)
		}
		quote, _, _ := domaintest.ValidScenario()
		traced, span := otel.Tracer("test").Start(ctx, "POST /quotes")
		if _, err := repository.Save(traced, quote); err != nil {
			t.Fatalf("save traced quote: %v", err)
		}
		span.End()
		if _, err := repository.Save(ctx, quote); err != nil {
			t.Fatalf("save untraced quote: %v", err)
		}
		var relayed []trace.SpanContext

		_, err := outbox.RelayQuoteReceived(ctx, 10, func(ctx context.Context, _ domain.QuoteReceived) error {
			relayed = append(relayed, trace.SpanContextFromContext(ctx))
			return nil
		})

		if err != nil || len(relayed) != 2 {
			t.Fatalf("expected two relayed events, got %d (%v)", len(relayed), err)
		}
		recorded := span.SpanContext()
		if !relayed[0].IsRemote() || relayed[0].TraceID() != recorded.TraceID() || relayed[0].SpanID() != recorded.SpanID() || !relayed[0].IsSampled() {
			t.Fatalf("expected the first event under trace %s span %s, got %+v", recorded.TraceID(), recorded.SpanID(), relayed[0])
		}
		if relayed[1].IsValid() {
			t.Fatalf("expected no trace on the untraced event, got %+v", relayed[1])
		}
	})

	t.Run("relays in order up to the limit", func(t *testing.T) {
		ids := save(t, 3)
		var events []domain.QuoteReceived

		relayed, err := outbox.RelayQuoteReceived(ctx, 2, collect(&events))

		if err != nil || relayed != 2 || !reflect.DeepEqual(aggregateIDs(events), ids[:2]) {
			t.Fatalf("expected quotes %v relayed, got %d and %v (%v)", ids[:2], relayed, aggregateIDs(events), err)
		}
		if pending := pendingIDs(t, pool); !reflect.DeepEqual(pending, ids[2:]) {
			t.Fatalf("expected %v still pending, got %v", ids[2:], pending)
		}
	})

	t.Run("stops at the first failure and keeps it for the next round", func(t *testing.T) {
		ids := save(t, 3)
		calls := 0
		failSecond := func(context.Context, domain.QuoteReceived) error {
			calls++
			if calls == 2 {
				return errBrokerDown
			}
			return nil
		}

		relayed, err := outbox.RelayQuoteReceived(ctx, 10, failSecond)

		if !errors.Is(err, errBrokerDown) || relayed != 1 || calls != 2 {
			t.Fatalf("expected to stop at the second event, got %d relayed after %d calls (%v)", relayed, calls, err)
		}
		if pending := pendingIDs(t, pool); !reflect.DeepEqual(pending, ids[1:]) {
			t.Fatalf("expected %v still pending, got %v", ids[1:], pending)
		}
	})

	t.Run("concurrent relays never deliver the same event", func(t *testing.T) {
		ids := save(t, 2)
		holding, release := make(chan struct{}), make(chan struct{})
		var first []domain.QuoteReceived
		done := make(chan error)
		go func() {
			_, err := outbox.RelayQuoteReceived(ctx, 1, func(ctx context.Context, event domain.QuoteReceived) error {
				first = append(first, event)
				close(holding)
				<-release
				return nil
			})
			done <- err
		}()
		<-holding
		var second []domain.QuoteReceived
		bounded, cancel := context.WithTimeout(ctx, 5*time.Second)
		defer cancel()

		_, err := outbox.RelayQuoteReceived(bounded, 10, collect(&second))
		close(release)

		if err != nil || <-done != nil {
			t.Fatalf("expected both relays to succeed, got %v", err)
		}
		if !reflect.DeepEqual(aggregateIDs(first), ids[:1]) || !reflect.DeepEqual(aggregateIDs(second), ids[1:]) {
			t.Fatalf("expected %v and %v, got %v and %v", ids[:1], ids[1:], aggregateIDs(first), aggregateIDs(second))
		}
	})

	t.Run("an event that cannot be deleted is not reported as relayed", func(t *testing.T) {
		ids := save(t, 2)
		rejectOutbox(t, pool, fmt.Sprintf("TRIGGER reject_outbox BEFORE DELETE ON outbox FOR EACH ROW WHEN (OLD.aggregate_id = %d)", ids[1]))
		var events []domain.QuoteReceived

		relayed, err := outbox.RelayQuoteReceived(ctx, 10, collect(&events))

		if err == nil || relayed != 0 {
			t.Fatalf("expected delete error with nothing relayed, got %d (%v)", relayed, err)
		}
		if pending := pendingIDs(t, pool); !reflect.DeepEqual(pending, ids) {
			t.Fatalf("expected %v still pending, got %v", ids, pending)
		}
	})

	t.Run("a relay that cannot commit is not reported as relayed", func(t *testing.T) {
		ids := save(t, 1)
		rejectOutbox(t, pool, "CONSTRAINT TRIGGER reject_outbox AFTER DELETE ON outbox DEFERRABLE INITIALLY DEFERRED FOR EACH ROW")
		var events []domain.QuoteReceived

		relayed, err := outbox.RelayQuoteReceived(ctx, 10, collect(&events))

		if err == nil || relayed != 0 {
			t.Fatalf("expected commit error with nothing relayed, got %d (%v)", relayed, err)
		}
		if pending := pendingIDs(t, pool); !reflect.DeepEqual(pending, ids) {
			t.Fatalf("expected %v still pending, got %v", ids, pending)
		}
	})

	t.Run("a query the database rejects is an error", func(t *testing.T) {
		save(t, 1)
		called := false

		_, err := outbox.RelayQuoteReceived(ctx, -1, func(context.Context, domain.QuoteReceived) error {
			called = true
			return nil
		})

		if err == nil || called {
			t.Fatalf("expected query error before publishing, got called=%v (%v)", called, err)
		}
	})

	t.Run("database unavailable", func(t *testing.T) {
		_, err := outbox.RelayQuoteReceived(canceledContext(), 10, collect(new([]domain.QuoteReceived)))

		if !errors.Is(err, context.Canceled) {
			t.Fatalf("expected context.Canceled, got %v", err)
		}
	})
}
