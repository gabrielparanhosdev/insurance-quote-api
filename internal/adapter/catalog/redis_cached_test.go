package catalog_test

import (
	"context"
	"errors"
	"log/slog"
	"reflect"
	"testing"
	"time"

	"github.com/alicebob/miniredis/v2"
	"github.com/redis/go-redis/v9"

	"github.com/gabrielparanhosdev/insurance-quote-api/internal/adapter/catalog"
	"github.com/gabrielparanhosdev/insurance-quote-api/internal/domain"
)

const redisTTL = 5 * time.Minute

type redisFixture struct {
	server *miniredis.Miniredis
	client *redis.Client
}

func newRedisFixture(t *testing.T) redisFixture {
	t.Helper()
	server := miniredis.RunT(t)
	client := redis.NewClient(&redis.Options{Addr: server.Addr(), MaxRetries: -1})
	t.Cleanup(func() { _ = client.Close() })
	return redisFixture{server: server, client: client}
}

func (f redisFixture) cached(next *countingCatalog) *catalog.RedisCached {
	return catalog.NewRedisCached(next, f.client, redisTTL, slog.New(slog.DiscardHandler))
}

func TestRedisCachedGetProduct(t *testing.T) {
	ctx := context.Background()

	t.Run("miss loads from catalog and stores with ttl", func(t *testing.T) {
		f := newRedisFixture(t)
		next := newCountingCatalog()

		product, err := f.cached(next).GetProduct(ctx, next.product.ID)

		if err != nil || !reflect.DeepEqual(product, next.product) {
			t.Fatalf("expected %+v, got %+v (%v)", next.product, product, err)
		}
		key := "catalog:v1:product:" + next.product.ID
		if !f.server.Exists(key) {
			t.Fatalf("expected key %s in redis", key)
		}
		if ttl := f.server.TTL(key); ttl != redisTTL {
			t.Fatalf("expected ttl %s, got %s", redisTTL, ttl)
		}
	})

	t.Run("hit is shared between instances", func(t *testing.T) {
		f := newRedisFixture(t)
		firstPod, secondPod := newCountingCatalog(), newCountingCatalog()
		_, _ = f.cached(firstPod).GetProduct(ctx, firstPod.product.ID)

		product, err := f.cached(secondPod).GetProduct(ctx, secondPod.product.ID)

		if err != nil || !reflect.DeepEqual(product, secondPod.product) {
			t.Fatalf("expected %+v, got %+v (%v)", secondPod.product, product, err)
		}
		if secondPod.productCalls != 0 {
			t.Fatalf("expected second instance to read from redis, got %d catalog calls", secondPod.productCalls)
		}
	})

	t.Run("errors are not cached", func(t *testing.T) {
		f := newRedisFixture(t)
		next := newCountingCatalog()
		next.err = domain.ErrProductNotFound

		_, err := f.cached(next).GetProduct(ctx, next.product.ID)

		if !errors.Is(err, domain.ErrProductNotFound) {
			t.Fatalf("expected ErrProductNotFound, got %v", err)
		}
		if keys := f.server.Keys(); len(keys) != 0 {
			t.Fatalf("expected nothing cached, got %v", keys)
		}
	})

	t.Run("expires after ttl", func(t *testing.T) {
		f := newRedisFixture(t)
		next := newCountingCatalog()
		cached := f.cached(next)
		_, _ = cached.GetProduct(ctx, next.product.ID)

		f.server.FastForward(redisTTL)
		_, _ = cached.GetProduct(ctx, next.product.ID)

		if next.productCalls != 2 {
			t.Fatalf("expected refresh after ttl, got %d catalog calls", next.productCalls)
		}
	})

	t.Run("redis down falls back to catalog", func(t *testing.T) {
		f := newRedisFixture(t)
		next := newCountingCatalog()
		f.server.Close()

		product, err := f.cached(next).GetProduct(ctx, next.product.ID)

		if err != nil || product.ID != next.product.ID {
			t.Fatalf("expected product from catalog, got %+v (%v)", product, err)
		}
		if next.productCalls != 1 {
			t.Fatalf("expected 1 catalog call, got %d", next.productCalls)
		}
	})

	t.Run("invalid entry is replaced", func(t *testing.T) {
		f := newRedisFixture(t)
		next := newCountingCatalog()
		key := "catalog:v1:product:" + next.product.ID
		_ = f.server.Set(key, "not json")

		product, err := f.cached(next).GetProduct(ctx, next.product.ID)

		if err != nil || product.ID != next.product.ID {
			t.Fatalf("expected product from catalog, got %+v (%v)", product, err)
		}
		if stored, _ := f.server.Get(key); stored == "not json" {
			t.Fatal("expected invalid entry to be replaced")
		}
	})
}

func TestRedisCachedGetOffer(t *testing.T) {
	ctx := context.Background()

	t.Run("hit after miss", func(t *testing.T) {
		f := newRedisFixture(t)
		next := newCountingCatalog()
		cached := f.cached(next)
		_, _ = cached.GetOffer(ctx, next.offer.ID)

		offer, err := cached.GetOffer(ctx, next.offer.ID)

		if err != nil || !reflect.DeepEqual(offer, next.offer) {
			t.Fatalf("expected %+v, got %+v (%v)", next.offer, offer, err)
		}
		if next.offerCalls != 1 {
			t.Fatalf("expected 1 catalog call, got %d", next.offerCalls)
		}
		if !f.server.Exists("catalog:v1:offer:" + next.offer.ID) {
			t.Fatal("expected offer key in redis")
		}
	})

	t.Run("errors are not cached", func(t *testing.T) {
		f := newRedisFixture(t)
		next := newCountingCatalog()
		next.err = errCatalogDown

		_, err := f.cached(next).GetOffer(ctx, next.offer.ID)

		if !errors.Is(err, errCatalogDown) {
			t.Fatalf("expected catalog error, got %v", err)
		}
		if keys := f.server.Keys(); len(keys) != 0 {
			t.Fatalf("expected nothing cached, got %v", keys)
		}
	})
}
