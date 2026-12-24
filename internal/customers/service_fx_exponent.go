package customers

import "golang.org/x/text/currency"

// Exponent is the ISO 4217 minor-unit exponent of a known currency (JPY 0, USD 2, KWD 3, CLF 4); ok is false for a code KnownCurrency refuses.
// The table is the one KnownCurrency validates against, so every currency a customer can carry has an exponent.
func Exponent(code string) (exp int, ok bool) {
	if !KnownCurrency(code) {
		return 0, false
	}
	u, err := currency.ParseISO(code)
	if err != nil {
		return 0, false
	}
	scale, _ := currency.Standard.Rounding(u)
	return scale, true
}
