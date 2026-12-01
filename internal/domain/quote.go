package domain

import "time"

type Category string

type Quote struct {
	ID                        int64
	InsurancePolicyID         *int64
	ProductID                 string
	OfferID                   string
	Category                  Category
	TotalMonthlyPremiumAmount Money
	TotalCoverageAmount       Money
	Coverages                 map[string]Money
	Assistances               []string
	Customer                  Customer
	CreatedAt                 time.Time
	UpdatedAt                 time.Time
}

type Customer struct {
	DocumentNumber string
	Name           string
	Type           string
	Gender         string
	DateOfBirth    string
	Email          string
	PhoneNumber    int64
}
