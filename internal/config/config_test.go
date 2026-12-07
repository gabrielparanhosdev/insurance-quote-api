package config_test

import (
	"strings"
	"testing"
	"time"

	"github.com/gabrielparanhosdev/insurance-quote-api/internal/config"
)

var allKeys = []string{
	"PORT",
	"API_DOCS_DIR",
	"CATALOG_URL",
	"CATALOG_TIMEOUT",
	"CATALOG_LOCAL_CACHE_TTL",
	"CATALOG_REDIS_CACHE_TTL",
	"REDIS_ADDR",
	"REDIS_TIMEOUT",
}

func clearEnv(t *testing.T) {
	t.Helper()
	for _, key := range allKeys {
		t.Setenv(key, "")
	}
}

func TestLoad(t *testing.T) {
	t.Run("defaults", func(t *testing.T) {
		clearEnv(t)

		got, err := config.Load()

		want := config.Config{
			Port:                 "8080",
			DocsDir:              "api",
			CatalogURL:           "http://localhost:8081",
			CatalogTimeout:       2 * time.Second,
			CatalogLocalCacheTTL: 30 * time.Second,
			CatalogRedisCacheTTL: 5 * time.Minute,
			RedisAddr:            "localhost:6379",
			RedisTimeout:         500 * time.Millisecond,
		}
		if err != nil || got != want {
			t.Fatalf("expected %+v, got %+v (%v)", want, got, err)
		}
	})

	t.Run("from environment", func(t *testing.T) {
		clearEnv(t)
		t.Setenv("PORT", "9090")
		t.Setenv("API_DOCS_DIR", "/srv/docs")
		t.Setenv("CATALOG_URL", "http://catalog:8080")
		t.Setenv("CATALOG_TIMEOUT", "1s")
		t.Setenv("CATALOG_LOCAL_CACHE_TTL", "10s")
		t.Setenv("CATALOG_REDIS_CACHE_TTL", "15m")
		t.Setenv("REDIS_ADDR", "redis:6379")
		t.Setenv("REDIS_TIMEOUT", "250ms")

		got, err := config.Load()

		want := config.Config{
			Port:                 "9090",
			DocsDir:              "/srv/docs",
			CatalogURL:           "http://catalog:8080",
			CatalogTimeout:       time.Second,
			CatalogLocalCacheTTL: 10 * time.Second,
			CatalogRedisCacheTTL: 15 * time.Minute,
			RedisAddr:            "redis:6379",
			RedisTimeout:         250 * time.Millisecond,
		}
		if err != nil || got != want {
			t.Fatalf("expected %+v, got %+v (%v)", want, got, err)
		}
	})

	t.Run("invalid durations", func(t *testing.T) {
		clearEnv(t)
		t.Setenv("CATALOG_TIMEOUT", "abc")
		t.Setenv("REDIS_TIMEOUT", "-1s")

		_, err := config.Load()

		if err == nil {
			t.Fatal("expected error, got nil")
		}
		for _, key := range []string{"CATALOG_TIMEOUT", "REDIS_TIMEOUT"} {
			if !strings.Contains(err.Error(), key) {
				t.Fatalf("expected error to mention %s, got %v", key, err)
			}
		}
	})
}
