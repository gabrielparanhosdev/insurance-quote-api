package domain_test

import (
	"github.com/gabrielparanhosdev/insurance-quote-api/internal/domain"
	"testing"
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
