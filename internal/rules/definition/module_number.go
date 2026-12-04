package definition

import (
	"errors"
	"strconv"
	"strings"
)

// maxExponent bounds the decimal exponent of a number (after the fraction is folded in), so no consumer is made to expand
// a huge power of ten. Numbers beyond 1e100000 or below 1e-100000 are refused.
const maxExponent = 100000

var errNumber = errors.New("definition: number out of range")

// normalizeNumber returns the canonical text of a JSON number (already syntactically valid). The value is written as an
// integer mantissa without trailing zeros and a power of ten: plain digits when the power is 0 to 20, otherwise
// "<digits>e<power>". Equal values give equal text (1, 1.0, 1e0 and 10e-1 are all "1"; 2.5 and 2.50 are "25e-1"; -0 is "0")
// and different values give different text. The text is never longer than the digits plus 22 characters.
func normalizeNumber(s string) (string, error) {
	neg := strings.HasPrefix(s, "-")
	s = strings.TrimPrefix(s, "-")
	mant, exps, _ := strings.Cut(strings.ToLower(s), "e")
	exp := 0
	if exps != "" {
		if len(strings.TrimLeft(strings.TrimLeft(exps, "+-"), "0")) > 9 {
			return "", errNumber
		}
		exp, _ = strconv.Atoi(exps)
	}
	ip, fp, _ := strings.Cut(mant, ".")
	digits := strings.TrimLeft(ip+fp, "0")
	exp -= len(fp)
	trimmed := strings.TrimRight(digits, "0")
	exp += len(digits) - len(trimmed)
	if trimmed == "" {
		return "0", nil
	}
	if exp > maxExponent || exp < -maxExponent {
		return "", errNumber
	}
	out := trimmed
	switch {
	case exp >= 0 && exp <= 20:
		out += strings.Repeat("0", exp)
	default:
		out += "e" + strconv.Itoa(exp)
	}
	if neg {
		out = "-" + out
	}
	return out, nil
}
