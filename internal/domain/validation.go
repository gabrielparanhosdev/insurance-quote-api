package domain

import (
	"strings"
)

type Violation struct {
	Field   string
	Message string
	Value   string
}

func (v Violation) String() string {
	if v.Value == "" {
		return v.Field + ": " + v.Message
	}
	return v.Field + ": " + v.Message + " (" + v.Value + ")"
}

type ValidationError struct {
	Violations []Violation
}

func (e *ValidationError) messages() []string {
	violations := make([]string, len(e.Violations))
	for i, v := range e.Violations {
		violations[i] = v.String()
	}
	return violations
}

func (e *ValidationError) Error() string {
	return "validation error: " + strings.Join(e.messages(), "; ")
}

type QuoteRule interface {
	Check(quote Quote, product Product, offer Offer) []Violation
}

func ValidateQuote(quote Quote, product Product, offer Offer, rules []QuoteRule) error {
	var violations []Violation
	for _, rule := range rules {
		violations = append(violations, rule.Check(quote, product, offer)...)
	}

	if len(violations) > 0 {
		return &ValidationError{Violations: violations}
	}
	return nil
}
