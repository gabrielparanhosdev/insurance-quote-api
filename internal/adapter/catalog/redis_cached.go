package catalog

import (
	"context"
	"encoding/json"
	"errors"
	"log/slog"
	"time"

	"github.com/redis/go-redis/v9"

	"github.com/gabrielparanhosdev/insurance-quote-api/internal/application"
	"github.com/gabrielparanhosdev/insurance-quote-api/internal/domain"
)

const redisKeyPrefix = "catalog:v1:"

type RedisCached struct {
	next   application.Catalog
	client redis.UniversalClient
	ttl    time.Duration
	logger *slog.Logger
}

func NewRedisCached(next application.Catalog, client redis.UniversalClient, ttl time.Duration, logger *slog.Logger) *RedisCached {
	return &RedisCached{next: next, client: client, ttl: ttl, logger: logger}
}

func (c *RedisCached) GetProduct(ctx context.Context, id string) (domain.Product, error) {
	return readThrough(ctx, c, "product:"+id, func() (domain.Product, error) {
		return c.next.GetProduct(ctx, id)
	})
}

func (c *RedisCached) GetOffer(ctx context.Context, id string) (domain.Offer, error) {
	return readThrough(ctx, c, "offer:"+id, func() (domain.Offer, error) {
		return c.next.GetOffer(ctx, id)
	})
}

func readThrough[V any](ctx context.Context, c *RedisCached, key string, load func() (V, error)) (V, error) {
	key = redisKeyPrefix + key

	var cached V
	if c.read(ctx, key, &cached) {
		return cached, nil
	}

	value, err := load()
	if err != nil {
		var zero V
		return zero, err
	}
	c.write(ctx, key, value)
	return value, nil
}

func (c *RedisCached) read(ctx context.Context, key string, target any) bool {
	data, err := c.client.Get(ctx, key).Bytes()
	if errors.Is(err, redis.Nil) {
		return false
	}
	if err != nil {
		c.logger.WarnContext(ctx, "catalog cache read failed", "key", key, "error", err)
		return false
	}
	if err := json.Unmarshal(data, target); err != nil {
		c.logger.WarnContext(ctx, "catalog cache entry is invalid", "key", key, "error", err)
		return false
	}
	return true
}

func (c *RedisCached) write(ctx context.Context, key string, value any) {
	data, err := json.Marshal(value)
	if err != nil {
		c.logger.WarnContext(ctx, "catalog cache entry not encoded", "key", key, "error", err)
		return
	}
	if err := c.client.Set(ctx, key, data, c.ttl).Err(); err != nil {
		c.logger.WarnContext(ctx, "catalog cache write failed", "key", key, "error", err)
	}
}
