package fracindex

import (
	"errors"
	"strings"
)

// Alphabet is ASCII ascending, so byte order (collate "C") equals numeric order.
const Alphabet = "0123456789ABCDEFGHIJKLMNOPQRSTUVWXYZabcdefghijklmnopqrstuvwxyz"

// ErrOrder is returned when lo is not strictly below a bounded hi.
var ErrOrder = errors.New("fracindex: lo must be < hi")

// MaxLen is the longest key ever returned or accepted (F08 section 8.2). Callers rebalance above 40 (RULE-7).
const MaxLen = 64

// ErrTooLong is returned when the key between the bounds would exceed MaxLen; the caller must rebalance and retry.
var ErrTooLong = errors.New("fracindex: key exceeds max length, rebalance")

// ErrAlphabet is returned when a bound has a byte outside Alphabet, ends in '0' or is longer than MaxLen.
var ErrAlphabet = errors.New("fracindex: invalid key")

// Between returns a key k with a < k < b ("" is unbounded on either side). It panics on invalid input or when
// the key would exceed MaxLen; use TryBetween when the bounds come from untrusted data or near exhaustion.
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
	k := mid(a, b)
	if len(k) > MaxLen {
		return "", ErrTooLong
	}
	return k, nil
}

func valid(k string) bool {
	if k == "" {
		return true
	}
	if len(k) > MaxLen || k[len(k)-1] == '0' {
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

// BetweenN returns n ascending keys strictly between lo and hi. It panics like Between; see TryBetweenN.
func BetweenN(lo, hi string, n int) []string {
	keys, err := TryBetweenN(lo, hi, n)
	if err != nil {
		panic(err)
	}
	return keys
}

// TryBetweenN is BetweenN returning an error (ErrOrder, ErrAlphabet, ErrTooLong) instead of panicking.
func TryBetweenN(lo, hi string, n int) ([]string, error) {
	if n <= 0 {
		return nil, nil
	}
	m, err := TryBetween(lo, hi)
	if err != nil || n == 1 {
		return []string{m}, err
	}
	k := (n - 1) / 2
	left, err := TryBetweenN(lo, m, k)
	if err != nil {
		return nil, err
	}
	right, err := TryBetweenN(m, hi, n-1-k)
	if err != nil {
		return nil, err
	}
	return append(append(left, m), right...), nil
}
