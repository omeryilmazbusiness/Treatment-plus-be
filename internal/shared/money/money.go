// Package money is the shared money type. Amount is integer minor units; no float.
package money

import (
	"fmt"
	"math"
	"strings"
)

// Currency is an ISO 4217 code. v1 set is closed.
type Currency string

const (
	TRY Currency = "TRY"
	EUR Currency = "EUR"
	USD Currency = "USD"
)

// Money is an amount in minor units (kuruş / cent) plus currency.
type Money struct {
	Amount   int64
	Currency Currency
}

func New(amount int64, currency Currency) (Money, error) {
	norm := Currency(strings.ToUpper(strings.TrimSpace(string(currency))))
	if !ValidCurrency(norm) {
		return Money{}, fmt.Errorf("money: unsupported currency %q", currency)
	}
	return Money{Amount: amount, Currency: norm}, nil
}

func Zero(currency Currency) Money {
	norm := Currency(strings.ToUpper(strings.TrimSpace(string(currency))))
	return Money{Amount: 0, Currency: norm}
}

func ValidCurrency(c Currency) bool {
	switch Currency(strings.ToUpper(strings.TrimSpace(string(c)))) {
	case TRY, EUR, USD:
		return true
	default:
		return false
	}
}

func (m Money) Add(other Money) (Money, error) {
	if m.Currency != other.Currency {
		return Money{}, fmt.Errorf("money: currency mismatch %s vs %s", m.Currency, other.Currency)
	}
	if (other.Amount > 0 && m.Amount > math.MaxInt64-other.Amount) ||
		(other.Amount < 0 && m.Amount < math.MinInt64-other.Amount) {
		return Money{}, fmt.Errorf("money: integer overflow on add")
	}
	return Money{Amount: m.Amount + other.Amount, Currency: m.Currency}, nil
}

func (m Money) Sub(other Money) (Money, error) {
	if m.Currency != other.Currency {
		return Money{}, fmt.Errorf("money: currency mismatch %s vs %s", m.Currency, other.Currency)
	}
	if (other.Amount < 0 && m.Amount > math.MaxInt64+other.Amount) ||
		(other.Amount > 0 && m.Amount < math.MinInt64+other.Amount) {
		return Money{}, fmt.Errorf("money: integer overflow on sub")
	}
	return Money{Amount: m.Amount - other.Amount, Currency: m.Currency}, nil
}

func (m Money) IsZero() bool { return m.Amount == 0 }
