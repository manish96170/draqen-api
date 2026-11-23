package fracindex

import (
	"errors"
	"strings"
)

// Alphabet is ASCII ascending, so byte order (collate "C") equals numeric order.
const Alphabet = "0123456789ABCDEFGHIJKLMNOPQRSTUVWXYZabcdefghijklmnopqrstuvwxyz"

// ErrOrder is returned when lo is not strictly below a bounded hi.
var ErrOrder = errors.New("fracindex: lo must be < hi")

// ErrAlphabet is returned when a bound has a byte outside Alphabet or ends in '0'.
var ErrAlphabet = errors.New("fracindex: invalid key")

// Between returns a key k with a < k < b ("" is unbounded on either side). It panics on invalid input;
// use TryBetween when the bounds come from untrusted data.
func Between(a, b string) string {
	k, err := TryBetween(a, b)
	if err != nil {
		panic(err)
	}
	return k
}

// TryBetween is Between returning an error instead of panicking.
func TryBetween(a, b string) (string, error) {
	if !valid(a) || !valid(b) {
		return "", ErrAlphabet
	}
	if b != "" && a >= b {
		return "", ErrOrder
	}
	return mid(a, b), nil
}

func valid(k string) bool {
	if k == "" {
		return true
	}
	if k[len(k)-1] == '0' {
		return false
	}
	for i := 0; i < len(k); i++ {
		if strings.IndexByte(Alphabet, k[i]) < 0 {
			return false
		}
	}
	return true
}

func digit(s string) int {
	if s == "" {
		return 0
	}
	return strings.IndexByte(Alphabet, s[0])
}

func mid(a, b string) string {
	if b != "" {
		n := 0
		for n < len(b) && (n < len(a) && a[n] == b[n] || n >= len(a) && b[n] == '0') {
			n++
		}
		if n > 0 {
			return b[:n] + mid(trim(a, n), b[n:])
		}
	}
	da, db := digit(a), len(Alphabet)
	if b != "" {
		db = digit(b)
	}
	if db-da > 1 {
		return string(Alphabet[(da+db)/2])
	}
	if len(b) > 1 {
		return b[:1]
	}
	return string(Alphabet[da]) + mid(trim(a, 1), "")
}

func trim(s string, n int) string {
	if n >= len(s) {
		return ""
	}
	return s[n:]
}

// BetweenN returns n ascending keys strictly between lo and hi. It panics on invalid input like Between.
func BetweenN(lo, hi string, n int) []string {
	if n <= 0 {
		return nil
	}
	if n == 1 {
		return []string{Between(lo, hi)}
	}
	m := Between(lo, hi)
	k := (n - 1) / 2
	return append(append(BetweenN(lo, m, k), m), BetweenN(m, hi, n-1-k)...)
}
