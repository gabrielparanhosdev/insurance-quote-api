package domain

import (
	"slices"
)

type ActiveCatalogRule struct{}

func (ActiveCatalogRule) Check(q Quote, p Product, o Offer) []Violation {
	var violations []Violation

	if !p.Active {
		violations = append(violations, Violation{Field: "product_id", Message: "product is inactive"})
	}
	if !o.Active {
		violations = append(violations, Violation{Field: "offer_id", Message: "offer is inactive"})
	}
	return violations
}

type OfferBelongsToProductRule struct{}

func (OfferBelongsToProductRule) Check(q Quote, p Product, o Offer) []Violation {
	if o.ProductID != q.ProductID || !slices.Contains(p.Offers, q.OfferID) {
		return []Violation{{Field: "offer_id", Message: "offer does not belong to product"}}
	}
	return nil
}

type CoveragesRule struct{}

func (CoveragesRule) Check(q Quote, p Product, o Offer) []Violation {
	var violations []Violation
	for name, amount := range q.Coverages {
		if limit, ok := o.Coverages[name]; !ok {
			violations = append(violations, Violation{Field: "coverages." + name, Message: "coverage not offered"})
		} else if amount > limit {
			violations = append(violations, Violation{Field: "coverages." + name, Message: "coverage exceeds maximum"})
		}
	}
	return violations
}
