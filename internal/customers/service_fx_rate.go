package customers

import (
	"math/big"
	"regexp"
	"strings"
)

// MaxRateIntDigits is the integer digits of a rate: 12 digits is above any real exchange rate (the weakest currencies trade near 1e5 per USD) and
// keeps every table far from the int64 range of the converted amounts; ErrOverflow still guards the result.
const MaxRateIntDigits = 12

// RateRuleMessage is the 422 text of a rejected rate (field rates.<ccy>); the contract description of FxRates.rates says the same.
const RateRuleMessage = "A plain positive decimal (no exponent notation such as 1e-2), at most 12 integer digits and 8 decimals."

// RateScale is the number of decimals of a rate (RULE-55: at most 8).
const RateScale = 8

var (
	rateRE  = regexp.MustCompile(`^[0-9]{1,12}(\.[0-9]{1,8})?$`)
	rateOne = new(big.Int).Exp(big.NewInt(10), big.NewInt(RateScale), nil)
)

// Rate is a positive decimal with at most 8 decimals, held as an integer count of 1e-8 (no float anywhere).
type Rate struct{ units *big.Int }

// ParseRate reads a plain decimal ("0.92", "151.5", "1"). An exponent, a sign, more than 8 decimals or zero is refused.
func ParseRate(s string) (Rate, bool) {
	if !rateRE.MatchString(s) {
		return Rate{}, false
	}
	whole, frac, _ := strings.Cut(s, ".")
	frac += strings.Repeat("0", RateScale-len(frac))
	n, ok := new(big.Int).SetString(whole+frac, 10)
	if !ok || n.Sign() <= 0 {
		return Rate{}, false
	}
	return Rate{units: n}, true
}

// String is the canonical decimal: no exponent, no trailing zeros, no trailing point ("0.92", "151.5", "1").
func (r Rate) String() string {
	if r.units == nil {
		return "0"
	}
	q, m := new(big.Int).QuoRem(r.units, rateOne, new(big.Int))
	frac := strings.TrimRight(strings.Repeat("0", RateScale-len(m.String()))+m.String(), "0")
	if frac == "" {
		return q.String()
	}
	return q.String() + "." + frac
}
