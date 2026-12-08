package catalog_test

import (
	"context"
	"errors"
	"reflect"
	"sync"
	"sync/atomic"
	"testing"
	"testing/synctest"
	"time"

	"github.com/gabrielparanhosdev/insurance-quote-api/internal/adapter/catalog"
	"github.com/gabrielparanhosdev/insurance-quote-api/internal/domain"
	"github.com/gabrielparanhosdev/insurance-quote-api/internal/domain/domaintest"
)

const cacheTTL = time.Minute

var errCatalogDown = errors.New("catalog down")

type countingCatalog struct {
	product      domain.Product
	offer        domain.Offer
	err          error
	productCalls int
	offerCalls   int
}

func newCountingCatalog() *countingCatalog {
	_, product, offer := domaintest.ValidScenario()
	return &countingCatalog{product: product, offer: offer}
}

func (c *countingCatalog) GetProduct(_ context.Context, _ string) (domain.Product, error) {
	c.productCalls++
	if c.err != nil {
		return domain.Product{}, c.err
	}
	return c.product, nil
}

func (c *countingCatalog) GetOffer(_ context.Context, _ string) (domain.Offer, error) {
	c.offerCalls++
	if c.err != nil {
		return domain.Offer{}, c.err
	}
	return c.offer, nil
}

func TestCachedGetProduct(t *testing.T) {
	ctx := context.Background()

	t.Run("second call served from cache", func(t *testing.T) {
		next := newCountingCatalog()
		cached := catalog.NewCached(next, cacheTTL)

		first, _ := cached.GetProduct(ctx, next.product.ID)
		second, err := cached.GetProduct(ctx, next.product.ID)

		if err != nil {
			t.Fatalf("expected nil, got %v", err)
		}
		if next.productCalls != 1 {
			t.Fatalf("expected 1 call to the catalog, got %d", next.productCalls)
		}
		if first.ID != next.product.ID || second.ID != next.product.ID {
			t.Fatalf("expected product %s, got %s and %s", next.product.ID, first.ID, second.ID)
		}
	})

	t.Run("different ids are cached apart", func(t *testing.T) {
		next := newCountingCatalog()
		cached := catalog.NewCached(next, cacheTTL)

		_, _ = cached.GetProduct(ctx, "product-a")
		_, _ = cached.GetProduct(ctx, "product-b")

		if next.productCalls != 2 {
			t.Fatalf("expected 2 calls to the catalog, got %d", next.productCalls)
		}
	})

	t.Run("errors are not cached", func(t *testing.T) {
		for _, err := range []error{errCatalogDown, domain.ErrProductNotFound} {
			next := newCountingCatalog()
			next.err = err
			cached := catalog.NewCached(next, cacheTTL)

			_, first := cached.GetProduct(ctx, next.product.ID)
			next.err = nil
			_, second := cached.GetProduct(ctx, next.product.ID)

			if !errors.Is(first, err) || second != nil {
				t.Fatalf("expected %v then nil, got %v then %v", err, first, second)
			}
			if next.productCalls != 2 {
				t.Fatalf("expected 2 calls to the catalog, got %d", next.productCalls)
			}
		}
	})

	t.Run("expires after ttl", func(t *testing.T) {
		synctest.Test(t, func(t *testing.T) {
			next := newCountingCatalog()
			cached := catalog.NewCached(next, cacheTTL)

			_, _ = cached.GetProduct(ctx, next.product.ID)
			time.Sleep(cacheTTL - time.Second)
			_, _ = cached.GetProduct(ctx, next.product.ID)
			if next.productCalls != 1 {
				t.Fatalf("expected cache hit before ttl, got %d calls", next.productCalls)
			}

			time.Sleep(time.Second)
			_, _ = cached.GetProduct(ctx, next.product.ID)
			if next.productCalls != 2 {
				t.Fatalf("expected refresh after ttl, got %d calls", next.productCalls)
			}
		})
	})
}

func TestCachedGetOffer(t *testing.T) {
	ctx := context.Background()

	t.Run("second call served from cache", func(t *testing.T) {
		next := newCountingCatalog()
		cached := catalog.NewCached(next, cacheTTL)

		_, _ = cached.GetOffer(ctx, next.offer.ID)
		offer, err := cached.GetOffer(ctx, next.offer.ID)

		if err != nil || offer.ID != next.offer.ID {
			t.Fatalf("expected offer %s, got %s (%v)", next.offer.ID, offer.ID, err)
		}
		if next.offerCalls != 1 {
			t.Fatalf("expected 1 call to the catalog, got %d", next.offerCalls)
		}
	})

	t.Run("errors are not cached", func(t *testing.T) {
		next := newCountingCatalog()
		next.err = domain.ErrOfferNotFound
		cached := catalog.NewCached(next, cacheTTL)

		_, first := cached.GetOffer(ctx, next.offer.ID)
		next.err = nil
		_, second := cached.GetOffer(ctx, next.offer.ID)

		if !errors.Is(first, domain.ErrOfferNotFound) || second != nil {
			t.Fatalf("expected not found then nil, got %v then %v", first, second)
		}
		if next.offerCalls != 2 {
			t.Fatalf("expected 2 calls to the catalog, got %d", next.offerCalls)
		}
	})

	t.Run("expires after ttl", func(t *testing.T) {
		synctest.Test(t, func(t *testing.T) {
			next := newCountingCatalog()
			cached := catalog.NewCached(next, cacheTTL)

			_, _ = cached.GetOffer(ctx, next.offer.ID)
			time.Sleep(cacheTTL)
			_, _ = cached.GetOffer(ctx, next.offer.ID)

			if next.offerCalls != 2 {
				t.Fatalf("expected refresh after ttl, got %d calls", next.offerCalls)
			}
		})
	})
}

func TestCachedIsolatesStoredValues(t *testing.T) {
	ctx := context.Background()

	t.Run("product", func(t *testing.T) {
		next := newCountingCatalog()
		_, want, _ := domaintest.ValidScenario()
		cached := catalog.NewCached(next, cacheTTL)

		miss, _ := cached.GetProduct(ctx, want.ID)
		miss.Offers[0] = "changed through the miss"
		hit, _ := cached.GetProduct(ctx, want.ID)
		hit.Offers[1] = "changed through the hit"
		got, _ := cached.GetProduct(ctx, want.ID)

		if !reflect.DeepEqual(got, want) {
			t.Fatalf("expected cached product untouched %+v, got %+v", want, got)
		}
	})

	t.Run("offer", func(t *testing.T) {
		next := newCountingCatalog()
		_, _, want := domaintest.ValidScenario()
		cached := catalog.NewCached(next, cacheTTL)

		miss, _ := cached.GetOffer(ctx, want.ID)
		miss.Coverages["Incêndio"] = 1
		miss.Assistances[0] = "changed through the miss"
		hit, _ := cached.GetOffer(ctx, want.ID)
		hit.Coverages["Roubo"] = 1
		hit.Assistances[1] = "changed through the hit"
		got, _ := cached.GetOffer(ctx, want.ID)

		if !reflect.DeepEqual(got, want) {
			t.Fatalf("expected cached offer untouched %+v, got %+v", want, got)
		}
	})
}

type gatedCatalog struct {
	product      domain.Product
	offer        domain.Offer
	release      chan struct{}
	productCalls atomic.Int32
	offerCalls   atomic.Int32
}

func newGatedCatalog() *gatedCatalog {
	_, product, offer := domaintest.ValidScenario()
	return &gatedCatalog{product: product, offer: offer, release: make(chan struct{})}
}

func (c *gatedCatalog) GetProduct(ctx context.Context, _ string) (domain.Product, error) {
	c.productCalls.Add(1)
	<-c.release
	if err := ctx.Err(); err != nil {
		return domain.Product{}, err
	}
	return c.product, nil
}

func (c *gatedCatalog) GetOffer(ctx context.Context, _ string) (domain.Offer, error) {
	c.offerCalls.Add(1)
	<-c.release
	if err := ctx.Err(); err != nil {
		return domain.Offer{}, err
	}
	return c.offer, nil
}

func TestCachedSharesConcurrentLoads(t *testing.T) {
	const callers = 10
	ctx := context.Background()

	t.Run("product", func(t *testing.T) {
		synctest.Test(t, func(t *testing.T) {
			next := newGatedCatalog()
			cached := catalog.NewCached(next, cacheTTL)
			products := make([]domain.Product, callers)
			var wg sync.WaitGroup
			for i := range callers {
				wg.Go(func() { products[i], _ = cached.GetProduct(ctx, next.product.ID) })
			}

			synctest.Wait()
			close(next.release)
			wg.Wait()

			if calls := next.productCalls.Load(); calls != 1 {
				t.Fatalf("expected 1 call to the catalog for %d callers, got %d", callers, calls)
			}
			products[0].Offers[0] = "changed by one caller"
			_, want, _ := domaintest.ValidScenario()
			if !reflect.DeepEqual(products[1], want) {
				t.Fatalf("expected each caller to get its own copy %+v, got %+v", want, products[1])
			}
		})
	})

	t.Run("offer", func(t *testing.T) {
		synctest.Test(t, func(t *testing.T) {
			next := newGatedCatalog()
			cached := catalog.NewCached(next, cacheTTL)
			offers := make([]domain.Offer, callers)
			var wg sync.WaitGroup
			for i := range callers {
				wg.Go(func() { offers[i], _ = cached.GetOffer(ctx, next.offer.ID) })
			}

			synctest.Wait()
			close(next.release)
			wg.Wait()

			if calls := next.offerCalls.Load(); calls != 1 {
				t.Fatalf("expected 1 call to the catalog for %d callers, got %d", callers, calls)
			}
			offers[0].Assistances[0] = "changed by one caller"
			_, _, want := domaintest.ValidScenario()
			if !reflect.DeepEqual(offers[1], want) {
				t.Fatalf("expected each caller to get its own copy %+v, got %+v", want, offers[1])
			}
		})
	})

	t.Run("caller that gives up does not cancel the others", func(t *testing.T) {
		synctest.Test(t, func(t *testing.T) {
			next := newGatedCatalog()
			cached := catalog.NewCached(next, cacheTTL)
			impatient, cancel := context.WithCancel(ctx)
			var impatientErr, patientErr error
			var patient domain.Product
			var wg sync.WaitGroup
			wg.Go(func() { _, impatientErr = cached.GetProduct(impatient, next.product.ID) })
			synctest.Wait()
			wg.Go(func() { patient, patientErr = cached.GetProduct(ctx, next.product.ID) })
			synctest.Wait()

			cancel()
			synctest.Wait()
			close(next.release)
			wg.Wait()

			if !errors.Is(impatientErr, context.Canceled) {
				t.Fatalf("expected context.Canceled for the caller that gave up, got %v", impatientErr)
			}
			if patientErr != nil || !reflect.DeepEqual(patient, next.product) {
				t.Fatalf("expected product for the patient caller, got %+v (%v)", patient, patientErr)
			}
			if calls := next.productCalls.Load(); calls != 1 {
				t.Fatalf("expected 1 call to the catalog, got %d", calls)
			}
		})
	})
}
