package domain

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
