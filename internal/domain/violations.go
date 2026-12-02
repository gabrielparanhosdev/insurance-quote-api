package domain

const (
	FieldProductID   = "product_id"
	FieldOfferID     = "offer_id"
	FieldCoverages   = "coverages"
	FieldAssistances = "assistances"
)

const (
	MsgProductInactive        = "product is inactive"
	MsgOfferInactive          = "offer is inactive"
	MsgOfferNotInProduct      = "offer does not belong to product"
	MsgCoverageNotOffered     = "coverage not offered"
	MsgCoverageExceedsMaximum = "coverage exceeds maximum"
	MsgAssistanceNotOffered   = "assistance not offered"
)
