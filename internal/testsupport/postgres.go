package testsupport

import (
	"context"
	"path/filepath"
	"testing"

	"github.com/testcontainers/testcontainers-go"
	tcpostgres "github.com/testcontainers/testcontainers-go/modules/postgres"
)

const postgresImage = "postgres:18.7-alpine"

func StartPostgres(t testing.TB) string {
	t.Helper()
	SkipWithoutDocker(t)
	ctx := context.Background()

	migrations, err := filepath.Glob(ProjectPath(t, "migrations", "*.up.sql"))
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
	return dsn
}
