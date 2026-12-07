package config

import (
	"cmp"
	"errors"
	"fmt"
	"os"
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
}

func Load() (Config, error) {
	var errs []error
	duration := func(key string, fallback time.Duration) time.Duration {
		value, err := durationEnv(key, fallback)
		if err != nil {
			errs = append(errs, err)
		}
		return value
	}

	cfg := Config{
		Port:                 stringEnv("PORT", "8080"),
		DocsDir:              stringEnv("API_DOCS_DIR", "api"),
		CatalogURL:           stringEnv("CATALOG_URL", "http://localhost:8081"),
		CatalogTimeout:       duration("CATALOG_TIMEOUT", 2*time.Second),
		CatalogLocalCacheTTL: duration("CATALOG_LOCAL_CACHE_TTL", 30*time.Second),
		CatalogRedisCacheTTL: duration("CATALOG_REDIS_CACHE_TTL", 5*time.Minute),
		RedisAddr:            stringEnv("REDIS_ADDR", "localhost:6379"),
		RedisTimeout:         duration("REDIS_TIMEOUT", 500*time.Millisecond),
	}
	return cfg, errors.Join(errs...)
}

func stringEnv(key, fallback string) string {
	return cmp.Or(os.Getenv(key), fallback)
}

func durationEnv(key string, fallback time.Duration) (time.Duration, error) {
	raw := os.Getenv(key)
	if raw == "" {
		return fallback, nil
	}
	value, err := time.ParseDuration(raw)
	if err != nil || value <= 0 {
		return 0, fmt.Errorf("%s must be a positive duration like 500ms or 2s, got %q", key, raw)
	}
	return value, nil
}
