package config_test

import (
	"testing"

	"github.com/gabrielparanhosdev/insurance-quote-api/internal/config"
)

func TestLoad(t *testing.T) {
	t.Run("defaults", func(t *testing.T) {
		t.Setenv("PORT", "")
		t.Setenv("API_DOCS_DIR", "")

		got := config.Load()

		want := config.Config{Port: "8080", DocsDir: "api"}
		if got != want {
			t.Fatalf("expected %+v, got %+v", want, got)
		}
	})

	t.Run("from environment", func(t *testing.T) {
		t.Setenv("PORT", "9090")
		t.Setenv("API_DOCS_DIR", "/srv/docs")

		got := config.Load()

		want := config.Config{Port: "9090", DocsDir: "/srv/docs"}
		if got != want {
			t.Fatalf("expected %+v, got %+v", want, got)
		}
	})
}
