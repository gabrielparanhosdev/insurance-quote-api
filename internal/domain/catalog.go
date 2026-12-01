package domain

import "time"

type Product struct {
	ID        string
	Name      string
	CreatedAt time.Time
	Active    bool
	Offers    []string
}

type Offer struct {
	ID                   string
	ProductID            string
	Name                 string
	CreatedAt            time.Time
	Active               bool
	Coverages            map[string]Money
	Assistances          []string
	MonthlyPremiumAmount PremiumRange
}

type PremiumRange struct {
	Min       Money
	Max       Money
	Suggested Money
}
