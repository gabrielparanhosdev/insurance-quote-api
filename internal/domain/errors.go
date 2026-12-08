package domain

import "errors"

var (
	ErrQuoteNotFound         = errors.New("quote not found")
	ErrProductNotFound       = errors.New("product not found")
	ErrOfferNotFound         = errors.New("offer not found")
	ErrPolicyAlreadyAttached = errors.New("quote already has another policy")
)
