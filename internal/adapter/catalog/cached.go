package catalog

import (
	"context"
	"maps"
	"slices"
	"time"

	"golang.org/x/sync/singleflight"

	"github.com/gabrielparanhosdev/insurance-quote-api/internal/application"
	"github.com/gabrielparanhosdev/insurance-quote-api/internal/domain"
)

type Cached struct {
	next         application.Catalog
	products     *ttlCache[domain.Product]
	offers       *ttlCache[domain.Offer]
	productLoads singleflight.Group
	offerLoads   singleflight.Group
}

func NewCached(next application.Catalog, ttl time.Duration) *Cached {
	return &Cached{
		next:     next,
		products: newTTLCache(ttl, cloneProduct),
		offers:   newTTLCache(ttl, cloneOffer),
	}
}

func (c *Cached) GetProduct(ctx context.Context, id string) (domain.Product, error) {
	return loadShared(ctx, c.products, &c.productLoads, id, func(ctx context.Context) (domain.Product, error) {
		return c.next.GetProduct(ctx, id)
	})
}

func (c *Cached) GetOffer(ctx context.Context, id string) (domain.Offer, error) {
	return loadShared(ctx, c.offers, &c.offerLoads, id, func(ctx context.Context) (domain.Offer, error) {
		return c.next.GetOffer(ctx, id)
	})
}

func loadShared[V any](
	ctx context.Context,
	cache *ttlCache[V],
	loads *singleflight.Group,
	id string,
	load func(context.Context) (V, error),
) (V, error) {
	var zero V
	if value, ok := cache.get(id); ok {
		return value, nil
	}

	result := loads.DoChan(id, func() (any, error) {
		value, err := load(context.WithoutCancel(ctx))
		if err != nil {
			return nil, err
		}
		cache.set(id, value)
		return value, nil
	})

	select {
	case <-ctx.Done():
		return zero, ctx.Err()
	case shared := <-result:
		if shared.Err != nil {
			return zero, shared.Err
		}
		return cache.clone(shared.Val.(V)), nil
	}
}

func cloneProduct(product domain.Product) domain.Product {
	product.Offers = slices.Clone(product.Offers)
	return product
}

func cloneOffer(offer domain.Offer) domain.Offer {
	offer.Coverages = maps.Clone(offer.Coverages)
	offer.Assistances = slices.Clone(offer.Assistances)
	return offer
}
