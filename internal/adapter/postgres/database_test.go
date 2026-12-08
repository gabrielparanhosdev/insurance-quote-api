package postgres_test

import (
	"context"
	"path/filepath"
	"testing"

	"github.com/jackc/pgx/v5/pgxpool"
	"github.com/testcontainers/testcontainers-go"
	tcpostgres "github.com/testcontainers/testcontainers-go/modules/postgres"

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

func rejectOutbox(t *testing.T, pool *pgxpool.Pool, trigger string) {
	t.Helper()
	for _, statement := range []string{
		`CREATE FUNCTION reject_outbox() RETURNS trigger LANGUAGE plpgsql AS $$ BEGIN RAISE EXCEPTION 'outbox unavailable'; END $$`,
		"CREATE " + trigger + " EXECUTE FUNCTION reject_outbox()",
	} {
		if _, err := pool.Exec(context.Background(), statement); err != nil {
			t.Fatalf("break outbox: %v", err)
		}
	}
	t.Cleanup(func() {
		_, _ = pool.Exec(context.Background(), "DROP TRIGGER reject_outbox ON outbox; DROP FUNCTION reject_outbox()")
	})
}

func canceledContext() context.Context {
	ctx, cancel := context.WithCancel(context.Background())
	cancel()
	return ctx
}
