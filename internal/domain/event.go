package domain

import "time"

type QuoteReceived struct {
	ID         string
	OccurredAt time.Time
	Quote      Quote
}
