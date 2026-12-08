package postgres_test

import (
	"context"
	"errors"
	"path/filepath"
	"reflect"
	"testing"
	"time"

	"github.com/jackc/pgx/v5/pgxpool"
	"github.com/testcontainers/testcontainers-go"
	tcpostgres "github.com/testcontainers/testcontainers-go/modules/postgres"

	"github.com/gabrielparanhosdev/insurance-quote-api/internal/adapter/postgres"
	"github.com/gabrielparanhosdev/insurance-quote-api/internal/domain"
	"github.com/gabrielparanhosdev/insurance-quote-api/internal/domain/domaintest"
	"github.com/gabrielparanhosdev/insurance-quote-api/internal/testsupport"
)

const postgresImage = "postgres:18.7-alpine"

func startDatabase(t *testing.T) *pgxpool.Pool {
	t.Helper()
	if testing.Short() {
		t.Skip("integration test needs Docker; skipped with -short")
	}
	ctx := context.Background()

	migrations, err := filepath.Glob(testsupport.ProjectPath(t, "migrations", "*.up.sql"))
	if err != nil || len(migrations) == 0 {
		t.Fatalf("expected migrations, got %v (%v)", migrations, err)
	}
	container, err := tcpostgres.Run(ctx, postgresImage,
		tcpostgres.WithDatabase("quotes"),
		tcpostgres.WithUsername("quotes"),
		tcpostgres.WithPassword("quotes"),
		tcpostgres.WithInitScripts(migrations...),
		tcpostgres.BasicWaitStrategies(),
	)
	testcontainers.CleanupContainer(t, container)
	if err != nil {
		t.Fatalf("start postgres: %v", err)
	}

	dsn, err := container.ConnectionString(ctx, "sslmode=disable")
	if err != nil {
		t.Fatalf("connection string: %v", err)
	}
	pool, err := pgxpool.New(ctx, dsn)
	if err != nil {
		t.Fatalf("connect: %v", err)
	}
	t.Cleanup(pool.Close)
	return pool
}

func canceledContext() context.Context {
	ctx, cancel := context.WithCancel(context.Background())
	cancel()
	return ctx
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

	t.Run("find unknown id", func(t *testing.T) {
		_, err := repository.FindByID(ctx, 999_999_999)

		if !errors.Is(err, domain.ErrQuoteNotFound) {
			t.Fatalf("expected ErrQuoteNotFound, got %v", err)
		}
	})

	t.Run("database failures are not reported as not found", func(t *testing.T) {
		quote, _, _ := domaintest.ValidScenario()

		_, saveErr := repository.Save(canceledContext(), quote)
		_, findErr := repository.FindByID(canceledContext(), 1)

		for _, err := range []error{saveErr, findErr} {
			if !errors.Is(err, context.Canceled) || errors.Is(err, domain.ErrQuoteNotFound) {
				t.Fatalf("expected wrapped context.Canceled, got %v", err)
			}
		}
	})
}
