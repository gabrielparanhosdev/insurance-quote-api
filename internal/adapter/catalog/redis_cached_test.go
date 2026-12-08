package catalog_test

import (
	"bytes"
	"context"
	"encoding/json"
	"errors"
	"log/slog"
	"os"
	"reflect"
	"strings"
	"testing"
	"time"

	"github.com/alicebob/miniredis/v2"
	"github.com/redis/go-redis/v9"

	"github.com/gabrielparanhosdev/insurance-quote-api/internal/adapter/catalog"
	"github.com/gabrielparanhosdev/insurance-quote-api/internal/domain"
	"github.com/gabrielparanhosdev/insurance-quote-api/internal/testsupport"
)

const redisTTL = 5 * time.Minute

type redisFixture struct {
	server *miniredis.Miniredis
	client *redis.Client
	logs   *bytes.Buffer
}

func newRedisFixture(t *testing.T) redisFixture {
	t.Helper()
	server := miniredis.RunT(t)
	client := redis.NewClient(&redis.Options{Addr: server.Addr(), MaxRetries: -1})
	t.Cleanup(func() { _ = client.Close() })
	return redisFixture{server: server, client: client, logs: &bytes.Buffer{}}
}

func (f redisFixture) cached(next *countingCatalog) *catalog.RedisCached {
	return catalog.NewRedisCached(next, f.client, redisTTL, slog.New(slog.NewTextHandler(f.logs, nil)))
}

func readMockBody(t *testing.T, name string) []byte {
	t.Helper()
	body, err := os.ReadFile(testsupport.ProjectPath(t, "mocks", "catalog", "__files", name))
	if err != nil {
		t.Fatalf("read mock body: %v", err)
	}
	return body
}

func assertSameJSON(t *testing.T, want, got []byte) {
	t.Helper()
	var wantValue, gotValue any
	if err := json.Unmarshal(want, &wantValue); err != nil {
		t.Fatalf("decode expected json: %v", err)
	}
	if err := json.Unmarshal(got, &gotValue); err != nil {
		t.Fatalf("decode stored json: %v", err)
	}
	if !reflect.DeepEqual(wantValue, gotValue) {
		t.Fatalf("expected %s, got %s", want, got)
	}
}

func TestRedisCachedGetProduct(t *testing.T) {
	ctx := context.Background()

	t.Run("stores the catalog format", func(t *testing.T) {
		f := newRedisFixture(t)
		next := newCountingCatalog()

		_, _ = f.cached(next).GetProduct(ctx, next.product.ID)

		stored, _ := f.server.Get("catalog:v2:product:" + next.product.ID)
		assertSameJSON(t, readMockBody(t, "products/"+next.product.ID+".json"), []byte(stored))
	})

	t.Run("reads entries in catalog format", func(t *testing.T) {
		f := newRedisFixture(t)
		next := newCountingCatalog()
		_ = f.server.Set("catalog:v2:product:"+next.product.ID, string(readMockBody(t, "products/"+next.product.ID+".json")))

		product, err := f.cached(next).GetProduct(ctx, next.product.ID)

		if err != nil || !reflect.DeepEqual(product, next.product) {
			t.Fatalf("expected %+v, got %+v (%v)", next.product, product, err)
		}
		if next.productCalls != 0 {
			t.Fatalf("expected no catalog calls, got %d", next.productCalls)
		}
	})

	t.Run("miss loads from catalog and stores with ttl", func(t *testing.T) {
		f := newRedisFixture(t)
		next := newCountingCatalog()

		product, err := f.cached(next).GetProduct(ctx, next.product.ID)

		if err != nil || !reflect.DeepEqual(product, next.product) {
			t.Fatalf("expected %+v, got %+v (%v)", next.product, product, err)
		}
		key := "catalog:v2:product:" + next.product.ID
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
		for _, msgid := range []string{"catalog.cache.read_failed", "catalog.cache.write_failed"} {
			if !strings.Contains(f.logs.String(), "level=WARN msg=") || !strings.Contains(f.logs.String(), "msgid="+msgid) {
				t.Fatalf("expected a warning with msgid %s, got %q", msgid, f.logs.String())
			}
		}
	})

	t.Run("invalid entry is replaced", func(t *testing.T) {
		f := newRedisFixture(t)
		next := newCountingCatalog()
		key := "catalog:v2:product:" + next.product.ID
		_ = f.server.Set(key, "not json")

		product, err := f.cached(next).GetProduct(ctx, next.product.ID)

		if err != nil || product.ID != next.product.ID {
			t.Fatalf("expected product from catalog, got %+v (%v)", product, err)
		}
		if stored, _ := f.server.Get(key); stored == "not json" {
			t.Fatal("expected invalid entry to be replaced")
		}
		if !strings.Contains(f.logs.String(), "msgid=catalog.cache.invalid_entry") {
			t.Fatalf("expected a warning about the invalid entry, got %q", f.logs.String())
		}
	})
}

func TestRedisCachedGetOffer(t *testing.T) {
	ctx := context.Background()

	t.Run("stores the catalog format", func(t *testing.T) {
		f := newRedisFixture(t)
		next := newCountingCatalog()

		_, _ = f.cached(next).GetOffer(ctx, next.offer.ID)

		stored, _ := f.server.Get("catalog:v2:offer:" + next.offer.ID)
		assertSameJSON(t, readMockBody(t, "offers/"+next.offer.ID+".json"), []byte(stored))
	})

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
		if !f.server.Exists("catalog:v2:offer:" + next.offer.ID) {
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
