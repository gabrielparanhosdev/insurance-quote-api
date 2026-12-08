package postgres_test

import (
	"context"
	"testing"

	"github.com/jackc/pgx/v5/pgxpool"

	"github.com/gabrielparanhosdev/insurance-quote-api/internal/testsupport"
)

func startDatabase(t *testing.T) *pgxpool.Pool {
	t.Helper()
	pool, err := pgxpool.New(context.Background(), testsupport.StartPostgres(t))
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
