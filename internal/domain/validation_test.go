package domain_test

import (
	"errors"
	"testing"

	"github.com/gabrielparanhosdev/insurance-quote-api/internal/domain"
)

func TestValidationErrorMessage(t *testing.T) {
	err := &domain.ValidationError{
		Violations: []domain.Violation{
			{Field: "product_id", Message: "product is inactive"},
			{Field: "offer_id", Message: "offer is inactive"},
		},
	}
	want := "validation error: product_id: product is inactive; offer_id: offer is inactive"
	if got := err.Error(); got != want {
		t.Fatalf("Error() = %q, want %q", got, want)
	}
}

type fakeRule struct {
	violations []domain.Violation
}

func (f fakeRule) Check(q domain.Quote, p domain.Product, o domain.Offer) []domain.Violation {
	return f.violations
}

func TestValidateQuoteCollectsAllViolations(t *testing.T) {
	rules := []domain.QuoteRule{
		fakeRule{violations: []domain.Violation{{Field: "a", Message: "x"}}},
		fakeRule{violations: []domain.Violation{{Field: "b", Message: "y"}}},
	}

	err := domain.ValidateQuote(domain.Quote{}, domain.Product{}, domain.Offer{}, rules)

	if err == nil {
		t.Fatal("expected error, got nil")
	}

	var vErr *domain.ValidationError
	if !errors.As(err, &vErr) {
		t.Fatalf("expected ValidationError, got %T", err)
	}
	if len(vErr.Violations) != 2 {
		t.Fatalf("expected 2 violations, got %d", len(vErr.Violations))
	}
}

func TestValidateQuoteWithoutRules(t *testing.T) {
	err := domain.ValidateQuote(domain.Quote{}, domain.Product{}, domain.Offer{}, []domain.QuoteRule{})
	if err != nil {
		t.Fatalf("expected nil, got %T", err)
	}
}

func TestValidateQuoteWithNoViolations(t *testing.T) {
	rules := []domain.QuoteRule{
		fakeRule{violations: []domain.Violation{}},
	}

	err := domain.ValidateQuote(domain.Quote{}, domain.Product{}, domain.Offer{}, rules)

	if err != nil {
		t.Fatalf("expected nil, got %T", err)
	}
}
