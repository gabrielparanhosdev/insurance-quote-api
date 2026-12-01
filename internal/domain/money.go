package domain

import "math"

type Money int64

func MoneyFromFloat(amount float64) Money {
	return Money(math.Round(amount * 100))
}

func (m Money) Float64() float64 {
	return float64(m) / 100
}
