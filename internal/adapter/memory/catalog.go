package memory

import (
	"context"
	"fmt"

	"github.com/gabrielparanhosdev/insurance-quote-api/internal/domain"
)

type Catalog struct {
	products map[string]domain.Product
	offers   map[string]domain.Offer
}

func NewCatalog(products []domain.Product, offers []domain.Offer) *Catalog {
	catalog := &Catalog{
		products: make(map[string]domain.Product, len(products)),
		offers:   make(map[string]domain.Offer, len(offers)),
	}
	for _, product := range products {
		catalog.products[product.ID] = product
	}
	for _, offer := range offers {
		catalog.offers[offer.ID] = offer
	}
	return catalog
}

func (c *Catalog) GetProduct(_ context.Context, id string) (domain.Product, error) {
	product, ok := c.products[id]
	if !ok {
		return domain.Product{}, fmt.Errorf("product %s: %w", id, domain.ErrProductNotFound)
	}
	return product, nil
}

func (c *Catalog) GetOffer(_ context.Context, id string) (domain.Offer, error) {
	offer, ok := c.offers[id]
	if !ok {
		return domain.Offer{}, fmt.Errorf("offer %s: %w", id, domain.ErrOfferNotFound)
	}
	return offer, nil
}
