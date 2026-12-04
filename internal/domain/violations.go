package domain

const (
	FieldProductID                 = "product_id"
	FieldOfferID                   = "offer_id"
	FieldCoverages                 = "coverages"
	FieldAssistances               = "assistances"
	FieldTotalMonthlyPremiumAmount = "total_monthly_premium_amount"
	FieldTotalCoverageAmount       = "total_coverage_amount"
)

const (
	MsgProductNotFound           = "product not found"
	MsgOfferNotFound             = "offer not found"
	MsgProductInactive           = "product is inactive"
	MsgOfferInactive             = "offer is inactive"
	MsgOfferNotInProduct         = "offer does not belong to product"
	MsgCoverageRequired          = "at least one coverage is required"
	MsgCoverageAmountNotPositive = "coverage amount must be positive"
	MsgCoverageNotOffered        = "coverage not offered"
	MsgCoverageExceedsMaximum    = "coverage exceeds maximum"
	MsgAssistanceNotOffered      = "assistance not offered"
	MsgPremiumBelowMinimum       = "premium below minimum"
	MsgPremiumAboveMaximum       = "premium above maximum"
	MsgCoverageTotalMismatch     = "total coverage amount does not match sum of coverages"
)
