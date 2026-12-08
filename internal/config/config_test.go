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
	"DATABASE_URL",
	"RABBITMQ_URL",
	"RABBITMQ_TIMEOUT",
	"OUTBOX_POLL_INTERVAL",
	"OUTBOX_BATCH_SIZE",
}

const (
	databaseURL = "postgres://app:secret@db:5432/quotes"
	rabbitmqURL = "amqp://app:secret@broker:5672/"
)

func minimalEnv(t *testing.T) {
	t.Helper()
	for _, key := range allKeys {
		t.Setenv(key, "")
	}
	t.Setenv("DATABASE_URL", databaseURL)
	t.Setenv("RABBITMQ_URL", rabbitmqURL)
}

func TestLoad(t *testing.T) {
	t.Run("defaults", func(t *testing.T) {
		minimalEnv(t)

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
			DatabaseURL:          databaseURL,
			RabbitMQURL:          rabbitmqURL,
			RabbitMQTimeout:      5 * time.Second,
			OutboxPollInterval:   time.Second,
			OutboxBatchSize:      100,
		}
		if err != nil || got != want {
			t.Fatalf("expected %+v, got %+v (%v)", want, got, err)
		}
	})

	t.Run("from environment", func(t *testing.T) {
		minimalEnv(t)
		t.Setenv("PORT", "9090")
		t.Setenv("API_DOCS_DIR", "/srv/docs")
		t.Setenv("CATALOG_URL", "http://catalog:8080")
		t.Setenv("CATALOG_TIMEOUT", "1s")
		t.Setenv("CATALOG_LOCAL_CACHE_TTL", "10s")
		t.Setenv("CATALOG_REDIS_CACHE_TTL", "15m")
		t.Setenv("REDIS_ADDR", "redis:6379")
		t.Setenv("REDIS_TIMEOUT", "250ms")
		t.Setenv("RABBITMQ_TIMEOUT", "3s")
		t.Setenv("OUTBOX_POLL_INTERVAL", "200ms")
		t.Setenv("OUTBOX_BATCH_SIZE", "50")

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
			DatabaseURL:          databaseURL,
			RabbitMQURL:          rabbitmqURL,
			RabbitMQTimeout:      3 * time.Second,
			OutboxPollInterval:   200 * time.Millisecond,
			OutboxBatchSize:      50,
		}
		if err != nil || got != want {
			t.Fatalf("expected %+v, got %+v (%v)", want, got, err)
		}
	})

	t.Run("connection urls are required", func(t *testing.T) {
		for _, key := range []string{"DATABASE_URL", "RABBITMQ_URL"} {
			t.Run(key, func(t *testing.T) {
				minimalEnv(t)
				t.Setenv(key, "")

				_, err := config.Load()

				if err == nil || !strings.Contains(err.Error(), key+" is required") {
					t.Fatalf("expected %s is required, got %v", key, err)
				}
			})
		}
	})

	t.Run("invalid durations", func(t *testing.T) {
		minimalEnv(t)
		t.Setenv("CATALOG_TIMEOUT", "abc")
		t.Setenv("REDIS_TIMEOUT", "-1s")
		t.Setenv("RABBITMQ_TIMEOUT", "0s")
		t.Setenv("OUTBOX_POLL_INTERVAL", "soon")

		_, err := config.Load()

		if err == nil {
			t.Fatal("expected error, got nil")
		}
		for _, key := range []string{"CATALOG_TIMEOUT", "REDIS_TIMEOUT", "RABBITMQ_TIMEOUT", "OUTBOX_POLL_INTERVAL"} {
			if !strings.Contains(err.Error(), key) {
				t.Fatalf("expected error to mention %s, got %v", key, err)
			}
		}
	})

	t.Run("invalid batch size", func(t *testing.T) {
		for _, raw := range []string{"abc", "0", "-5", "1.5"} {
			t.Run(raw, func(t *testing.T) {
				minimalEnv(t)
				t.Setenv("OUTBOX_BATCH_SIZE", raw)

				_, err := config.Load()

				if err == nil || !strings.Contains(err.Error(), "OUTBOX_BATCH_SIZE") {
					t.Fatalf("expected error mentioning OUTBOX_BATCH_SIZE, got %v", err)
				}
			})
		}
	})

	t.Run("https catalog url", func(t *testing.T) {
		minimalEnv(t)
		t.Setenv("CATALOG_URL", "https://catalog.example.com/v1")

		got, err := config.Load()

		if err != nil || got.CatalogURL != "https://catalog.example.com/v1" {
			t.Fatalf("expected https url to be accepted, got %q (%v)", got.CatalogURL, err)
		}
	})

	t.Run("invalid catalog url", func(t *testing.T) {
		for _, raw := range []string{
			"catalog:8080",
			"/catalog",
			"ftp://catalog:8080",
			"http://",
			"http://bad host",
		} {
			t.Run(raw, func(t *testing.T) {
				minimalEnv(t)
				t.Setenv("CATALOG_URL", raw)

				_, err := config.Load()

				if err == nil || !strings.Contains(err.Error(), "CATALOG_URL") {
					t.Fatalf("expected error mentioning CATALOG_URL, got %v", err)
				}
			})
		}
	})

	t.Run("reports every invalid variable", func(t *testing.T) {
		minimalEnv(t)
		t.Setenv("CATALOG_URL", "catalog:8080")
		t.Setenv("REDIS_TIMEOUT", "abc")

		_, err := config.Load()

		for _, key := range []string{"CATALOG_URL", "REDIS_TIMEOUT"} {
			if err == nil || !strings.Contains(err.Error(), key) {
				t.Fatalf("expected error to mention %s, got %v", key, err)
			}
		}
	})
}
