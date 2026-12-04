package domain

import (
	"maps"
	"slices"
)

type ActiveCatalogRule struct{}

func (ActiveCatalogRule) Check(quote Quote, product Product, offer Offer) []Violation {
	var violations []Violation

	if !product.Active {
		violations = append(violations, Violation{Field: FieldProductID, Message: MsgProductInactive, Value: quote.ProductID})
	}
	if !offer.Active {
		violations = append(violations, Violation{Field: FieldOfferID, Message: MsgOfferInactive, Value: quote.OfferID})
	}
	return violations
}

type OfferBelongsToProductRule struct{}

func (OfferBelongsToProductRule) Check(quote Quote, product Product, offer Offer) []Violation {
	if offer.ProductID != quote.ProductID || !slices.Contains(product.Offers, quote.OfferID) {
		return []Violation{{Field: FieldOfferID, Message: MsgOfferNotInProduct, Value: quote.OfferID}}
	}
	return nil
}

type CoverageAmountRule struct{}

func (CoverageAmountRule) Check(quote Quote, _ Product, _ Offer) []Violation {
	if len(quote.Coverages) == 0 {
		return []Violation{{Field: FieldCoverages, Message: MsgCoverageRequired}}
	}

	var violations []Violation
	for _, name := range slices.Sorted(maps.Keys(quote.Coverages)) {
		if quote.Coverages[name] <= 0 {
			violations = append(violations, Violation{Field: FieldCoverages, Message: MsgCoverageAmountNotPositive, Value: name})
		}
	}
	return violations
}

type CoveragesRule struct{}

func (CoveragesRule) Check(quote Quote, _ Product, offer Offer) []Violation {
	var violations []Violation
	for _, name := range slices.Sorted(maps.Keys(quote.Coverages)) {
		amount := quote.Coverages[name]
		if limit, ok := offer.Coverages[name]; !ok {
			violations = append(violations, Violation{Field: FieldCoverages, Message: MsgCoverageNotOffered, Value: name})
		} else if amount > limit {
			violations = append(violations, Violation{Field: FieldCoverages, Message: MsgCoverageExceedsMaximum, Value: name})
		}
	}
	return violations
}

type AssistancesRule struct{}

func (AssistancesRule) Check(quote Quote, _ Product, offer Offer) []Violation {
	var violations []Violation
	for _, assistance := range quote.Assistances {
		if !slices.Contains(offer.Assistances, assistance) {
			violations = append(violations, Violation{Field: FieldAssistances, Message: MsgAssistanceNotOffered, Value: assistance})
		}
	}
	return violations
}

type PremiumRangeRule struct{}

func (PremiumRangeRule) Check(quote Quote, _ Product, offer Offer) []Violation {
	var violations []Violation
	premium := quote.TotalMonthlyPremiumAmount
	limits := offer.MonthlyPremiumAmount

	if premium < limits.Min {
		violations = append(violations, Violation{Field: FieldTotalMonthlyPremiumAmount, Message: MsgPremiumBelowMinimum, Value: premium.String()})
	}
	if premium > limits.Max {
		violations = append(violations, Violation{Field: FieldTotalMonthlyPremiumAmount, Message: MsgPremiumAboveMaximum, Value: premium.String()})
	}

	return violations
}

type CoverageTotalRule struct{}

func (CoverageTotalRule) Check(quote Quote, _ Product, _ Offer) []Violation {
	var sum Money
	for _, amount := range quote.Coverages {
		sum += amount
	}

	if sum != quote.TotalCoverageAmount {
		return []Violation{{Field: FieldTotalCoverageAmount, Message: MsgCoverageTotalMismatch, Value: quote.TotalCoverageAmount.String()}}
	}
	return nil
}

func DefaultQuoteRules() []QuoteRule {
	return []QuoteRule{
		ActiveCatalogRule{},
		OfferBelongsToProductRule{},
		CoverageAmountRule{},
		CoveragesRule{},
		AssistancesRule{},
		PremiumRangeRule{},
		CoverageTotalRule{},
	}
}
