package main

import (
	"context"
	"log/slog"
	"net/http"
	"strings"
	"testing"
	"time"

	"github.com/gabrielparanhosdev/insurance-quote-api/internal/testsupport"
)

const (
	unreachableDatabase = "postgres://quotes:quotes@127.0.0.1:1/quotes"
	unreachableBroker   = "amqp://quotes:quotes@127.0.0.1:1/"
)

func TestNewServerBoundsEveryPhase(t *testing.T) {
	srv := newServer(":0", http.NotFoundHandler())

	for _, tt := range []struct {
		name string
		got  time.Duration
	}{
		{name: "read header", got: srv.ReadHeaderTimeout},
		{name: "read", got: srv.ReadTimeout},
		{name: "write", got: srv.WriteTimeout},
		{name: "idle", got: srv.IdleTimeout},
	} {
		if tt.got <= 0 {
			t.Errorf("expected a %s timeout, got %s", tt.name, tt.got)
		}
	}
	if srv.ReadHeaderTimeout > srv.ReadTimeout {
		t.Errorf("expected read header timeout %s within read timeout %s", srv.ReadHeaderTimeout, srv.ReadTimeout)
	}
}

func runBriefly(t *testing.T) error {
	t.Helper()
	ctx, cancel := context.WithTimeout(context.Background(), startTimeout)
	defer cancel()
	return run(ctx, slog.New(slog.NewJSONHandler(t.Output(), nil)))
}

func TestRunFailsToStart(t *testing.T) {
	docs := testsupport.ProjectPath(t, "api")

	for _, tc := range []struct {
		name string
		env  map[string]string
		want string
	}{
		{name: "invalid config", env: map[string]string{"DATABASE_URL": ""}, want: "config: DATABASE_URL is required"},
		{name: "missing api docs", env: map[string]string{"API_DOCS_DIR": t.TempDir()}, want: "api docs:"},
		{name: "malformed database url", env: map[string]string{"DATABASE_URL": "postgres://%"}, want: "database:"},
		{name: "unreachable database", env: map[string]string{}, want: "database:"},
	} {
		t.Run(tc.name, func(t *testing.T) {
			t.Setenv("API_DOCS_DIR", docs)
			t.Setenv("DATABASE_URL", unreachableDatabase)
			t.Setenv("RABBITMQ_URL", unreachableBroker)
			for key, value := range tc.env {
				t.Setenv(key, value)
			}

			err := runBriefly(t)

			if err == nil || !strings.Contains(err.Error(), tc.want) {
				t.Fatalf("expected an error with %q, got %v", tc.want, err)
			}
		})
	}
}
