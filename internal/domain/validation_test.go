package domain_test

import (
	"errors"
	"slices"
	"testing"

	"github.com/gabrielparanhosdev/insurance-quote-api/internal/domain"
	"github.com/gabrielparanhosdev/insurance-quote-api/internal/domain/domaintest"
)

func TestValidationErrorMessage(t *testing.T) {
	t.Run("without value", func(t *testing.T) {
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
	})

	t.Run("with value", func(t *testing.T) {
		err := &domain.ValidationError{
			Violations: []domain.Violation{
				{Field: "coverages", Message: "coverage not offered", Value: "Vendaval"},
				{Field: "assistances", Message: "assistance not offered", Value: "Guincho"},
			},
		}
		want := "validation error: coverages: coverage not offered (Vendaval); assistances: assistance not offered (Guincho)"
		if got := err.Error(); got != want {
			t.Fatalf("Error() = %q, want %q", got, want)
		}
	})
}

type fakeRule struct {
	violations []domain.Violation
}

func (f fakeRule) Check(_ domain.Quote, _ domain.Product, _ domain.Offer) []domain.Violation {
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

func TestDefaultQuoteRulesAcceptsValidScenario(t *testing.T) {
	quote, product, offer := domaintest.ValidScenario()

	err := domain.ValidateQuote(quote, product, offer, domain.DefaultQuoteRules())

	if err != nil {
		t.Fatalf("expected nil, got %v", err)
	}
}

func TestDefaultQuoteRulesCollectsViolationsFromAllRules(t *testing.T) {
	quote, product, offer := domaintest.ValidScenario()
	product.Active = false
	quote.Assistances = append(quote.Assistances, "Guincho")
	quote.TotalMonthlyPremiumAmount = domain.MoneyFromFloat(49.99)

	err := domain.ValidateQuote(quote, product, offer, domain.DefaultQuoteRules())

	var vErr *domain.ValidationError
	if !errors.As(err, &vErr) {
		t.Fatalf("expected ValidationError, got %v", err)
	}
	want := []domain.Violation{
		{Field: domain.FieldProductID, Message: domain.MsgProductInactive, Value: quote.ProductID},
		{Field: domain.FieldAssistances, Message: domain.MsgAssistanceNotOffered, Value: "Guincho"},
		{Field: domain.FieldTotalMonthlyPremiumAmount, Message: domain.MsgPremiumBelowMinimum, Value: "49.99"},
	}
	if !slices.Equal(vErr.Violations, want) {
		t.Fatalf("expected %v, got %v", want, vErr.Violations)
	}
}

func TestDefaultQuoteRulesRejectsQuoteWithoutCoverages(t *testing.T) {
	quote, product, offer := domaintest.ValidScenario()
	quote.Coverages = nil
	quote.TotalCoverageAmount = 0

	err := domain.ValidateQuote(quote, product, offer, domain.DefaultQuoteRules())

	var vErr *domain.ValidationError
	if !errors.As(err, &vErr) {
		t.Fatalf("expected ValidationError, got %v", err)
	}
	want := []domain.Violation{
		{Field: domain.FieldCoverages, Message: domain.MsgCoverageRequired},
	}
	if !slices.Equal(vErr.Violations, want) {
		t.Fatalf("expected %v, got %v", want, vErr.Violations)
	}
}
