package market

import (
	"errors"
	"math/big"
)

type Market struct {
	Symbol string
	Quote  Currency
	Base   Currency
}

var (
	ErrNotPositive = errors.New("quantity and price must be positive")
	ErrOverflow    = errors.New("order notional overflows int64")
	ErrInvalidSide = errors.New("side must be buy or sell")
)

type rounding int

const (
	roundDown rounding = iota
	roundUp
)

func (m *Market) notional(quantity, price int64, mode rounding) (int64, error) {
	if quantity <= 0 || price <= 0 {
		return 0, ErrNotPositive
	}

	product := new(big.Int).Mul(big.NewInt(quantity), big.NewInt(price))
	scale := big.NewInt(m.Base.Scale())

	quotient, remainder := new(big.Int).QuoRem(product, scale, new(big.Int))

	if mode == roundUp && remainder.Sign() != 0 {
		quotient.Add(quotient, big.NewInt(1))
	}
	if !quotient.IsInt64() {
		return 0, ErrOverflow
	}

	return quotient.Int64(), nil
}

// FillCost reports the quote amount that changes hands for one fill of a buy
// order, given prior: the unscaled quantity × price of that order's earlier
// fills.
//
// Rounding each fill up on its own lets the parts add up to more than the lock.
// Charging the difference between the rounded-up totals before and after this
// fill instead sums to ceil(total / scale), which never exceeds what Spends
// locked, because every fill price is at or below the buyer's limit.
func (m *Market) FillCost(prior *big.Int, quantity, price int64) (int64, error) {
	if quantity <= 0 || price <= 0 || prior.Sign() < 0 {
		return 0, ErrNotPositive
	}

	scale := big.NewInt(m.Base.Scale())
	after := new(big.Int).Mul(big.NewInt(quantity), big.NewInt(price))
	after.Add(after, prior)

	cost := new(big.Int).Sub(ceilDiv(after, scale), ceilDiv(prior, scale))
	if !cost.IsInt64() {
		return 0, ErrOverflow
	}
	return cost.Int64(), nil
}

func ceilDiv(n, d *big.Int) *big.Int {
	quotient, remainder := new(big.Int).QuoRem(n, d, new(big.Int))
	if remainder.Sign() > 0 {
		quotient.Add(quotient, big.NewInt(1))
	}
	return quotient
}

// Locks reports which currency a side's funds are held in while an order rests.
//
// A buy locks quote to pay with, a sell locks the base it is selling. Releasing
// a cancelled order needs this without knowing the amount, which is why it is
// separate from Spends rather than read off it.
func (m *Market) Locks(side string) (Currency, error) {
	switch side {
	case "buy":
		return m.Quote, nil
	case "sell":
		return m.Base, nil
	}
	return Currency{}, ErrInvalidSide
}

// Spends reports the currency debited and the amount to lock.
func (m *Market) Spends(side string, quantity int64, price int64) (Currency, int64, error) {

	if quantity <= 0 || price <= 0 {
		return Currency{}, 0, ErrNotPositive
	}

	switch side {
	case "buy":
		cost, err := m.notional(quantity, price, roundUp)
		return m.Quote, cost, err
	case "sell":
		return m.Base, quantity, nil
	}
	return Currency{}, 0, ErrInvalidSide

}

// Receives reports the currency credited, and the amount on a full fill.
// func (m Market) Receives(side Side, quantity, price int64) (Currency, int64, error)
