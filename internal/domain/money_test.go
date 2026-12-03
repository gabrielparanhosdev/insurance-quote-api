package domain_test

import (
	"testing"

	"github.com/gabrielparanhosdev/insurance-quote-api/internal/domain"
)

func TestMoneyFromFloat(t *testing.T) {
	tests := []struct {
		name  string
		input float64
		want  domain.Money
	}{
		{name: "prêmio do exemplo", input: 75.25, want: 7525},
		{name: "máximo da oferta", input: 100.74, want: 10074},
		{name: "cobertura grande", input: 825000.00, want: 82500000},
		{name: "soma com erro de float", input: 0.1 + 0.2, want: 30},
		{name: "arredonda meio centavo para cima", input: 10.005, want: 1001},
		{name: "zero", input: 0, want: 0},
	}

	for _, tt := range tests {
		t.Run(tt.name, func(t *testing.T) {
			if got := domain.MoneyFromFloat(tt.input); got != tt.want {
				t.Fatalf("MoneyFromFloat(%v) = %d, want %d", tt.input, got, tt.want)
			}
		})
	}
}

func TestMoneyFloat64(t *testing.T) {
	tests := []struct {
		name  string
		input domain.Money
		want  float64
	}{
		{name: "centavos", input: 7525, want: 75.25},
		{name: "valor inteiro", input: 82500000, want: 825000},
		{name: "zero", input: 0, want: 0},
	}

	for _, tt := range tests {
		t.Run(tt.name, func(t *testing.T) {
			if got := tt.input.Float64(); got != tt.want {
				t.Fatalf("Money(%d).Float64() = %v, want %v", tt.input, got, tt.want)
			}
		})
	}
}

func TestMoneySumMatchesExampleTotal(t *testing.T) {
	coverages := []float64{250000.00, 500000.00, 75000.00}

	var total domain.Money
	for _, c := range coverages {
		total += domain.MoneyFromFloat(c)
	}

	if want := domain.MoneyFromFloat(825000.00); total != want {
		t.Fatalf("total = %d, want %d", total, want)
	}
}

func TestMoneyString(t *testing.T) {
	tests := []struct {
		name  string
		input domain.Money
		want  string
	}{
		{name: "centavos", input: 7525, want: "75.25"},
		{name: "valor inteiro", input: 82500000, want: "825000.00"},
		{name: "zero", input: 0, want: "0.00"},
	}

	for _, tt := range tests {
		t.Run(tt.name, func(t *testing.T) {
			if got := tt.input.String(); got != tt.want {
				t.Fatalf("Money(%d).String() = %q, want %q", tt.input, got, tt.want)
			}
		})
	}
}
