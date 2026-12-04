package audit

import (
	"encoding/json"
	"fmt"
	"strconv"
	"strings"
)

// maxNumberLen bounds the text of one number: PostgreSQL's numeric holds up to 131,072 digits before and 16,383 after the point, plus an exponent.
const maxNumberLen = 140000

// integerOf reads a JSON number that PostgreSQL's jsonb kept in another spelling (1.0, 1.00, 1e0, 10e-1, any run of trailing zeros: jsonb equals
// them to 1, and audit.check_metadata accepts them) and returns its integer value, by digit arithmetic so that no spelling costs more than its own
// length. A fraction, or a value beyond 2^53, has no canonical form here.
func integerOf(x json.Number) (int64, error) {
	refuse := func() (int64, error) { return 0, fmt.Errorf("%w: number %.40q", ErrNotCanonical, string(x)) }
	s := string(x)
	if len(s) == 0 || len(s) > maxNumberLen {
		return refuse()
	}
	neg := s[0] == '-'
	s = strings.TrimPrefix(s, "-")
	exp := 0
	if i := strings.IndexAny(s, "eE"); i >= 0 {
		e, err := strconv.Atoi(strings.TrimPrefix(s[i+1:], "+"))
		if err != nil || e > maxNumberLen || e < -maxNumberLen {
			return refuse()
		}
		exp, s = e, s[:i]
	}
	ip, fp, _ := strings.Cut(s, ".")
	digits := strings.TrimLeft(ip+fp, "0")
	if ip == "" || strings.Trim(ip+fp, "0123456789") != "" {
		return refuse()
	}
	if digits == "" {
		return 0, nil
	}
	point := len(ip) - (len(ip+fp) - len(digits)) + exp // digits before the decimal point once leading zeros are dropped
	if (point < len(digits) && strings.Trim(digits[max(point, 0):], "0") != "") || point > 16 {
		return refuse() // a non-zero digit after the point (this includes every value below 1 but 0), or a value of 1e16 and more
	}
	whole := digits[:min(point, len(digits))] + strings.Repeat("0", max(point-len(digits), 0))
	n, err := strconv.ParseInt(whole, 10, 64)
	if err != nil || n > 1<<53 {
		return refuse()
	}
	if neg {
		n = -n
	}
	return n, nil
}
