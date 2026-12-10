package postgres_test

import (
	"context"
	"errors"
	"reflect"
	"slices"
	"sync"
	"testing"
	"time"

	"github.com/jackc/pgx/v5/pgxpool"

	"github.com/gabrielparanhosdev/insurance-quote-api/internal/adapter/postgres"
	"github.com/gabrielparanhosdev/insurance-quote-api/internal/domain"
	"github.com/gabrielparanhosdev/insurance-quote-api/internal/domain/domaintest"
)

func waitForLockWaiters(t *testing.T, pool *pgxpool.Pool, want int) {
	t.Helper()
	deadline := time.Now().Add(5 * time.Second)
	for {
		var waiting int
		err := pool.QueryRow(context.Background(), "SELECT count(*) FROM pg_stat_activity WHERE wait_event_type = 'Lock'").Scan(&waiting)
		if err == nil && waiting == want {
			return
		}
		if time.Now().After(deadline) {
			t.Fatalf("expected %d sessions waiting on the quote, got %d (%v)", want, waiting, err)
		}
		time.Sleep(10 * time.Millisecond)
	}
}

func TestQuoteRepository(t *testing.T) {
	pool := startDatabase(t)
	repository := postgres.NewQuoteRepository(pool)
	ctx := context.Background()

	t.Run("save assigns id and timestamps from the database", func(t *testing.T) {
		quote, _, _ := domaintest.ValidScenario()
		before := time.Now().Add(-time.Second)

		first, err := repository.Save(ctx, quote)
		if err != nil {
			t.Fatalf("save: %v", err)
		}
		second, _ := repository.Save(ctx, quote)

		if first.ID <= 0 || second.ID <= first.ID {
			t.Fatalf("expected increasing ids, got %d and %d", first.ID, second.ID)
		}
		if first.CreatedAt.Before(before) || !first.UpdatedAt.Equal(first.CreatedAt) {
			t.Fatalf("expected recent created_at equal to updated_at, got %v and %v", first.CreatedAt, first.UpdatedAt)
		}
		if first.CreatedAt.Location() != time.UTC {
			t.Fatalf("expected timestamps in UTC, got %v", first.CreatedAt.Location())
		}
	})

	t.Run("find returns exactly what was saved", func(t *testing.T) {
		quote, _, _ := domaintest.ValidScenario()
		saved, _ := repository.Save(ctx, quote)

		found, err := repository.FindByID(ctx, saved.ID)

		if err != nil {
			t.Fatalf("find: %v", err)
		}
		if !reflect.DeepEqual(found, saved) {
			t.Fatalf("expected %+v, got %+v", saved, found)
		}
	})

	t.Run("stores money in cents and customer in snake case", func(t *testing.T) {
		quote, _, _ := domaintest.ValidScenario()
		saved, _ := repository.Save(ctx, quote)

		var premium, fire int64
		var document string
		err := pool.QueryRow(ctx, `
			SELECT total_monthly_premium_amount_cents, (coverages->>'Incêndio')::bigint, customer->>'document_number'
			FROM quotes WHERE id = $1`, saved.ID).Scan(&premium, &fire, &document)

		if err != nil {
			t.Fatalf("read row: %v", err)
		}
		if premium != 7525 || fire != 25_000_000 || document != "36205578900" {
			t.Fatalf("expected 7525, 25000000 and 36205578900, got %d, %d and %q", premium, fire, document)
		}
	})

	t.Run("save records insurance-quote-received in the outbox", func(t *testing.T) {
		quote, _, _ := domaintest.ValidScenario()
		saved, _ := repository.Save(ctx, quote)

		var eventType, document string
		var version int
		var occurredAt time.Time
		var payloadID, premium int64
		err := pool.QueryRow(ctx, `
			SELECT event_type, uuid_extract_version(id), occurred_at,
				(payload->>'id')::bigint, (payload->>'total_monthly_premium_amount_cents')::bigint,
				payload->'customer'->>'document_number'
			FROM outbox WHERE aggregate_id = $1`, saved.ID).Scan(&eventType, &version, &occurredAt, &payloadID, &premium, &document)

		if err != nil {
			t.Fatalf("read outbox: %v", err)
		}
		if eventType != "insurance-quote-received" || version != 7 {
			t.Fatalf("expected insurance-quote-received with a uuid v7 id, got %q and version %d", eventType, version)
		}
		if !occurredAt.Equal(saved.CreatedAt) {
			t.Fatalf("expected the event to occur at %v, got %v", saved.CreatedAt, occurredAt)
		}
		if payloadID != saved.ID || premium != 7525 || document != "36205578900" {
			t.Fatalf("expected snapshot of quote %d, got id %d, premium %d and document %q", saved.ID, payloadID, premium, document)
		}
	})

	t.Run("quote is not saved when its event cannot be recorded", func(t *testing.T) {
		rejectOutbox(t, pool, "TRIGGER reject_outbox BEFORE INSERT ON outbox FOR EACH ROW")
		var before, after int64
		_ = pool.QueryRow(ctx, "SELECT count(*) FROM quotes").Scan(&before)
		quote, _, _ := domaintest.ValidScenario()

		_, err := repository.Save(ctx, quote)

		_ = pool.QueryRow(ctx, "SELECT count(*) FROM quotes").Scan(&after)
		if err == nil || after != before {
			t.Fatalf("expected save to fail without storing the quote, got %d quotes before and %d after (%v)", before, after, err)
		}
	})

	t.Run("find reads the insurance policy id", func(t *testing.T) {
		quote, _, _ := domaintest.ValidScenario()
		saved, _ := repository.Save(ctx, quote)
		if _, err := pool.Exec(ctx, "UPDATE quotes SET insurance_policy_id = 756969 WHERE id = $1", saved.ID); err != nil {
			t.Fatalf("set policy: %v", err)
		}

		found, _ := repository.FindByID(ctx, saved.ID)

		if found.InsurancePolicyID == nil || *found.InsurancePolicyID != 756969 {
			t.Fatalf("expected policy 756969, got %v", found.InsurancePolicyID)
		}
	})

	t.Run("attach policy stores it on the quote", func(t *testing.T) {
		quote, _, _ := domaintest.ValidScenario()
		saved, _ := repository.Save(ctx, quote)

		err := repository.AttachPolicy(ctx, saved.ID, 756969)

		found, _ := repository.FindByID(ctx, saved.ID)
		if err != nil {
			t.Fatalf("attach: %v", err)
		}
		if found.InsurancePolicyID == nil || *found.InsurancePolicyID != 756969 {
			t.Fatalf("expected policy 756969, got %v", found.InsurancePolicyID)
		}
		if !found.UpdatedAt.After(saved.UpdatedAt) {
			t.Fatalf("expected updated_at after %v, got %v", saved.UpdatedAt, found.UpdatedAt)
		}
	})

	t.Run("attaching the same policy again changes nothing", func(t *testing.T) {
		quote, _, _ := domaintest.ValidScenario()
		saved, _ := repository.Save(ctx, quote)
		_ = repository.AttachPolicy(ctx, saved.ID, 756969)
		attached, _ := repository.FindByID(ctx, saved.ID)

		err := repository.AttachPolicy(ctx, saved.ID, 756969)

		found, _ := repository.FindByID(ctx, saved.ID)
		if err != nil {
			t.Fatalf("expected the same policy to be accepted again, got %v", err)
		}
		if !reflect.DeepEqual(found, attached) {
			t.Fatalf("expected the quote to stay %+v, got %+v", attached, found)
		}
	})

	t.Run("a quote keeps its first policy", func(t *testing.T) {
		quote, _, _ := domaintest.ValidScenario()
		saved, _ := repository.Save(ctx, quote)
		_ = repository.AttachPolicy(ctx, saved.ID, 756969)

		err := repository.AttachPolicy(ctx, saved.ID, 846969)

		found, _ := repository.FindByID(ctx, saved.ID)
		if !errors.Is(err, domain.ErrPolicyAlreadyAttached) {
			t.Fatalf("expected ErrPolicyAlreadyAttached, got %v", err)
		}
		if found.InsurancePolicyID == nil || *found.InsurancePolicyID != 756969 {
			t.Fatalf("expected policy 756969 to stay, got %v", found.InsurancePolicyID)
		}
	})

	t.Run("concurrent policies for one quote attach only one", func(t *testing.T) {
		quote, _, _ := domaintest.ValidScenario()
		saved, _ := repository.Save(ctx, quote)
		ctx, cancel := context.WithTimeout(ctx, 5*time.Second)
		defer cancel()
		lock, err := pool.Begin(ctx)
		if err != nil {
			t.Fatalf("begin: %v", err)
		}
		defer func() { _ = lock.Rollback(context.Background()) }()
		if _, err := lock.Exec(ctx, "SELECT FROM quotes WHERE id = $1 FOR UPDATE", saved.ID); err != nil {
			t.Fatalf("lock quote: %v", err)
		}

		policies := []int64{756969, 846969}
		errs := make([]error, len(policies))
		var attaching sync.WaitGroup
		for i, policyID := range policies {
			attaching.Go(func() { errs[i] = repository.AttachPolicy(ctx, saved.ID, policyID) })
		}
		waitForLockWaiters(t, pool, len(policies))
		if err := lock.Commit(ctx); err != nil {
			t.Fatalf("release quote: %v", err)
		}
		attaching.Wait()

		found, _ := repository.FindByID(ctx, saved.ID)
		winner := slices.Index(errs, nil)
		if winner < 0 || !errors.Is(errs[1-winner], domain.ErrPolicyAlreadyAttached) {
			t.Fatalf("expected one success and one ErrPolicyAlreadyAttached, got %v", errs)
		}
		if found.InsurancePolicyID == nil || *found.InsurancePolicyID != policies[winner] {
			t.Fatalf("expected policy %d, got %v", policies[winner], found.InsurancePolicyID)
		}
	})

	t.Run("find unknown id", func(t *testing.T) {
		_, err := repository.FindByID(ctx, 999_999_999)

		if !errors.Is(err, domain.ErrQuoteNotFound) {
			t.Fatalf("expected ErrQuoteNotFound, got %v", err)
		}
	})

	t.Run("attach to unknown quote", func(t *testing.T) {
		err := repository.AttachPolicy(ctx, 999_999_999, 756969)

		if !errors.Is(err, domain.ErrQuoteNotFound) {
			t.Fatalf("expected ErrQuoteNotFound, got %v", err)
		}
	})

	t.Run("database failures are not reported as not found", func(t *testing.T) {
		quote, _, _ := domaintest.ValidScenario()

		_, saveErr := repository.Save(canceledContext(), quote)
		_, findErr := repository.FindByID(canceledContext(), 1)
		attachErr := repository.AttachPolicy(canceledContext(), 1, 756969)

		for _, err := range []error{saveErr, findErr, attachErr} {
			if !errors.Is(err, context.Canceled) || errors.Is(err, domain.ErrQuoteNotFound) {
				t.Fatalf("expected wrapped context.Canceled, got %v", err)
			}
		}
	})
}
