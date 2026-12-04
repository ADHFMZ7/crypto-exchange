package agentmcp

import (
	"errors"
	"fmt"
	"math/big"
	"strings"
)

// Agents speak in decimal strings ("0.015" BTC, "60000.50" USD); the exchange
// speaks integer minor units. This is the only place the two meet, the same way
// lib/decimal is for the frontend. Amounts never pass through a float.

var errAmount = errors.New("amount must be a plain positive decimal like 0.015")

// toMinor converts a decimal string to minor units at the given exponent,
// refusing anything finer than one minor unit rather than rounding it away.
func toMinor(text string, exponent int) (int64, error) {
	text = strings.TrimSpace(text)
	whole, frac, _ := strings.Cut(text, ".")
	if whole == "" {
		whole = "0"
	}
	if !digits(whole) || (frac != "" && !digits(frac)) {
		return 0, errAmount
	}
	frac = strings.TrimRight(frac, "0") // trailing zeros are not precision
	if len(frac) > exponent {
		return 0, fmt.Errorf("%s has more than %d decimal places", text, exponent)
	}
	frac += strings.Repeat("0", exponent-len(frac))
	n, ok := new(big.Int).SetString(whole+frac[:exponent], 10)
	if !ok || !n.IsInt64() {
		return 0, fmt.Errorf("%s is too large", text)
	}
	if n.Sign() == 0 {
		return 0, errAmount
	}
	return n.Int64(), nil
}

func digits(s string) bool {
	for _, r := range s {
		if r < '0' || r > '9' {
			return false
		}
	}
	return s != ""
}

// toDecimal renders minor units as a decimal string with every place shown.
func toDecimal(minor int64, exponent int) string {
	sign := ""
	if minor < 0 {
		sign, minor = "-", -minor
	}
	s := fmt.Sprintf("%0*d", exponent+1, minor)
	if exponent == 0 {
		return sign + s
	}
	return sign + s[:len(s)-exponent] + "." + s[len(s)-exponent:]
}
