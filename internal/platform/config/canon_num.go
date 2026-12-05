package config

import (
	"math"
	"math/big"
	"strconv"
	"strings"
)

const maxExponent = 400

// canonNumber is the canonical text of one JSON number literal (see Canonical).
func canonNumber(lit string) (string, error) {
	if i := strings.IndexAny(lit, "eE"); i >= 0 {
		if e, err := strconv.Atoi(strings.TrimPrefix(lit[i+1:], "+")); err != nil || e > maxExponent || e < -maxExponent {
			return "", bad("number %q has an exponent beyond %d", lit, maxExponent)
		}
	}
	f, _ := strconv.ParseFloat(lit, 64)
	if math.IsInf(f, 0) || math.IsNaN(f) {
		return "", bad("number %q is out of range", lit)
	}
	exact, ok := new(big.Rat).SetString(lit)
	if !ok {
		return "", bad("number %q", lit)
	}
	// float64 form when its shortest text means the same value as the literal (0.1, 1e30); otherwise the exact value (a big integer, 3.0000000000000000001)
	if s := es6(f); isSameValue(s, exact) {
		return s, nil
	}
	return exactDecimal(lit), nil
}

// es6 is Number.prototype.toString, the number form of RFC 8785.
func es6(f float64) string {
	if f == 0 {
		return "0"
	}
	sign := ""
	if f < 0 {
		sign, f = "-", -f
	}
	m := strconv.FormatFloat(f, 'e', -1, 64) // d.ddde+XX
	mant, exp, _ := strings.Cut(m, "e")
	e, _ := strconv.Atoi(exp)
	digits := strings.Replace(mant, ".", "", 1)
	k, n := len(digits), e+1
	switch {
	case k <= n && n <= 21:
		return sign + digits + strings.Repeat("0", n-k)
	case 0 < n && n <= 21:
		return sign + digits[:n] + "." + digits[n:]
	case -6 < n && n <= 0:
		return sign + "0." + strings.Repeat("0", -n) + digits
	}
	s := "+"
	if n-1 < 0 {
		s = "-"
	}
	x := n - 1
	if x < 0 {
		x = -x
	}
	if k == 1 {
		return sign + digits + "e" + s + strconv.Itoa(x)
	}
	return sign + digits[:1] + "." + digits[1:] + "e" + s + strconv.Itoa(x)
}

// exactDecimal writes a value float64 cannot hold: sign, significant digits without leading or trailing zeros, "e", signed exponent of the last digit.
func exactDecimal(lit string) string {
	sign := ""
	if strings.HasPrefix(lit, "-") {
		sign, lit = "-", lit[1:]
	}
	exp := 0
	if i := strings.IndexAny(lit, "eE"); i >= 0 {
		exp, _ = strconv.Atoi(strings.TrimPrefix(lit[i+1:], "+"))
		lit = lit[:i]
	}
	whole, frac, _ := strings.Cut(lit, ".")
	digits := strings.TrimLeft(whole+frac, "0")
	exp -= len(frac)
	trimmed := strings.TrimRight(digits, "0")
	exp += len(digits) - len(trimmed)
	s := "+"
	if exp < 0 {
		s, exp = "-", -exp
	}
	return sign + trimmed + "e" + s + strconv.Itoa(exp)
}

func isSameValue(text string, v *big.Rat) bool {
	r, ok := new(big.Rat).SetString(text)
	return ok && r.Cmp(v) == 0
}
