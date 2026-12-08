package config

import (
	"cmp"
	"errors"
	"fmt"
	"net/url"
	"os"
	"strconv"
	"time"
)

type Config struct {
	Port                 string
	DocsDir              string
	CatalogURL           string
	CatalogTimeout       time.Duration
	CatalogLocalCacheTTL time.Duration
	CatalogRedisCacheTTL time.Duration
	RedisAddr            string
	RedisTimeout         time.Duration
	DatabaseURL          string
	RabbitMQURL          string
	RabbitMQTimeout      time.Duration
	OutboxPollInterval   time.Duration
	OutboxBatchSize      int
}

func Load() (Config, error) {
	var env envReader
	cfg := Config{
		Port:                 env.text("PORT", "8080"),
		DocsDir:              env.text("API_DOCS_DIR", "api"),
		CatalogURL:           env.httpURL("CATALOG_URL", "http://localhost:8081"),
		CatalogTimeout:       env.duration("CATALOG_TIMEOUT", 2*time.Second),
		CatalogLocalCacheTTL: env.duration("CATALOG_LOCAL_CACHE_TTL", 30*time.Second),
		CatalogRedisCacheTTL: env.duration("CATALOG_REDIS_CACHE_TTL", 5*time.Minute),
		RedisAddr:            env.text("REDIS_ADDR", "localhost:6379"),
		RedisTimeout:         env.duration("REDIS_TIMEOUT", 500*time.Millisecond),
		DatabaseURL:          env.required("DATABASE_URL"),
		RabbitMQURL:          env.required("RABBITMQ_URL"),
		RabbitMQTimeout:      env.duration("RABBITMQ_TIMEOUT", 5*time.Second),
		OutboxPollInterval:   env.duration("OUTBOX_POLL_INTERVAL", time.Second),
		OutboxBatchSize:      env.positiveInt("OUTBOX_BATCH_SIZE", 100),
	}
	return cfg, errors.Join(env.errs...)
}

type envReader struct {
	errs []error
}

func (r *envReader) text(key, fallback string) string {
	return cmp.Or(os.Getenv(key), fallback)
}

func (r *envReader) required(key string) string {
	value := os.Getenv(key)
	if value == "" {
		r.errs = append(r.errs, fmt.Errorf("%s is required", key))
	}
	return value
}

func (r *envReader) httpURL(key, fallback string) string {
	raw := r.text(key, fallback)
	parsed, err := url.Parse(raw)
	if err != nil || (parsed.Scheme != "http" && parsed.Scheme != "https") || parsed.Host == "" {
		r.errs = append(r.errs, fmt.Errorf("%s must be an absolute http or https URL like http://catalog:8080, got %q", key, raw))
		return ""
	}
	return raw
}

func (r *envReader) duration(key string, fallback time.Duration) time.Duration {
	raw := os.Getenv(key)
	if raw == "" {
		return fallback
	}
	value, err := time.ParseDuration(raw)
	if err != nil || value <= 0 {
		r.errs = append(r.errs, fmt.Errorf("%s must be a positive duration like 500ms or 2s, got %q", key, raw))
		return 0
	}
	return value
}

func (r *envReader) positiveInt(key string, fallback int) int {
	raw := os.Getenv(key)
	if raw == "" {
		return fallback
	}
	value, err := strconv.Atoi(raw)
	if err != nil || value <= 0 {
		r.errs = append(r.errs, fmt.Errorf("%s must be a positive integer like 100, got %q", key, raw))
		return 0
	}
	return value
}
