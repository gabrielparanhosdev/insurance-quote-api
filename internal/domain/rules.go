package domain

import (
	"slices"
)

type ActiveCatalogRule struct{}

func (ActiveCatalogRule) Check(q Quote, p Product, o Offer) []Violation {
	var violations []Violation

	if !p.Active {
		violations = append(violations, Violation{Field: "product_id", Message: "product is inactive", Value: q.ProductID})
	}
	if !o.Active {
		violations = append(violations, Violation{Field: "offer_id", Message: "offer is inactive", Value: q.OfferID})
	}
	return violations
}

type OfferBelongsToProductRule struct{}

func (OfferBelongsToProductRule) Check(q Quote, p Product, o Offer) []Violation {
	if o.ProductID != q.ProductID || !slices.Contains(p.Offers, q.OfferID) {
		return []Violation{{Field: "offer_id", Message: "offer does not belong to product", Value: q.OfferID}}
	}
	return nil
}

type CoveragesRule struct{}

func (CoveragesRule) Check(q Quote, p Product, o Offer) []Violation {
	var violations []Violation
	for name, amount := range q.Coverages {
		if limit, ok := o.Coverages[name]; !ok {
			violations = append(violations, Violation{Field: "coverages", Message: "coverage not offered", Value: name})
		} else if amount > limit {
			violations = append(violations, Violation{Field: "coverages", Message: "coverage exceeds maximum", Value: name})
		}
	}
	return violations
}

type AssistancesRule struct{}

func (AssistancesRule) Check(q Quote, p Product, o Offer) []Violation {
	var violations []Violation
	for _, assistance := range q.Assistances {
		if !slices.Contains(o.Assistances, assistance) {
			violations = append(violations, Violation{Field: "assistances", Message: "assistance not offered", Value: assistance})
		}
	}
	return violations
}
