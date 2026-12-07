package catalog

import (
	"context"
	"maps"
	"slices"
	"time"

	"github.com/gabrielparanhosdev/insurance-quote-api/internal/application"
	"github.com/gabrielparanhosdev/insurance-quote-api/internal/domain"
)

type Cached struct {
	next     application.Catalog
	products *ttlCache[domain.Product]
	offers   *ttlCache[domain.Offer]
}

func NewCached(next application.Catalog, ttl time.Duration) *Cached {
	return &Cached{
		next:     next,
		products: newTTLCache(ttl, cloneProduct),
		offers:   newTTLCache(ttl, cloneOffer),
	}
}

func (c *Cached) GetProduct(ctx context.Context, id string) (domain.Product, error) {
	if product, ok := c.products.get(id); ok {
		return product, nil
	}

	product, err := c.next.GetProduct(ctx, id)
	if err != nil {
		return domain.Product{}, err
	}
	c.products.set(id, product)
	return product, nil
}

func (c *Cached) GetOffer(ctx context.Context, id string) (domain.Offer, error) {
	if offer, ok := c.offers.get(id); ok {
		return offer, nil
	}

	offer, err := c.next.GetOffer(ctx, id)
	if err != nil {
		return domain.Offer{}, err
	}
	c.offers.set(id, offer)
	return offer, nil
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
