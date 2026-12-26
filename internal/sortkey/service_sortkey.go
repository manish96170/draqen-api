package sortkey

import (
	"errors"

	"github.com/manish96170/draqen-api/internal/platform/fracindex"
)

// Alphabet is ASCII ascending, so bytewise (collate "C") order equals numeric order.
const Alphabet = fracindex.Alphabet

const (
	// MaxLen is the longest key accepted or returned (F08 8.2).
	MaxLen = fracindex.MaxLen
	// RebalanceLen is the length above which a caller enqueues issues.rebalance_sort_keys (RULE-7).
	RebalanceLen = 40
	// MaxN bounds BetweenN so a hostile count cannot allocate without limit.
	MaxN = 1000
)

var (
	// ErrOrder: lo is not strictly below a bounded hi.
	ErrOrder = fracindex.ErrOrder
	// ErrAlphabet: a bound is outside the alphabet, ends in '0' or is longer than MaxLen.
	ErrAlphabet = fracindex.ErrAlphabet
	// ErrTooLong: the result would exceed MaxLen; rebalance and retry.
	ErrTooLong = fracindex.ErrTooLong
	// ErrCount: n is negative or above MaxN.
	ErrCount = errors.New("sortkey: n out of range")
)

// Valid reports whether k is a stored key: non-empty, alphabet only, no trailing '0', at most MaxLen bytes.
func Valid(k string) bool {
	return k != "" && validBound(k)
}

// validBound accepts "" (unbounded) and every stored key.
func validBound(k string) bool {
	if k == "" {
		return true
	}
	if len(k) > MaxLen || k[len(k)-1] == '0' {
		return false
	}
	for i := 0; i < len(k); i++ {
		if !isDigit(k[i]) {
			return false
		}
	}
	return true
}

func isDigit(c byte) bool {
	return c >= '0' && c <= '9' || c >= 'A' && c <= 'Z' || c >= 'a' && c <= 'z'
}

// NeedsRebalance reports whether k is long enough that RULE-7 requires a rebalance job.
func NeedsRebalance(k string) bool {
	return len(k) > RebalanceLen
}

// TryBetween returns a key k with lo < k < hi; "" is unbounded on either side. It never panics.
func TryBetween(lo, hi string) (string, error) {
	return fracindex.TryBetween(lo, hi)
}

// TryBetweenN returns exactly n strictly increasing keys between lo and hi (n == 0 gives an empty slice).
// The result is deterministic, so a retried reorder assigns the same keys.
func TryBetweenN(lo, hi string, n int) ([]string, error) {
	if n < 0 || n > MaxN {
		return nil, ErrCount
	}
	if n == 0 {
		if _, err := fracindex.TryBetween(lo, hi); err != nil {
			return nil, err
		}
		return []string{}, nil
	}
	keys, err := fracindex.TryBetweenN(lo, hi, n)
	if err != nil {
		return nil, err
	}
	if len(keys) != n {
		return nil, ErrOrder
	}
	return keys, nil
}

// Between is TryBetween for tests and known-valid inputs. It panics with an error wrapping ErrOrder, ErrAlphabet
// or ErrTooLong (recover and errors.Is to inspect). Production reorder code MUST use TryBetween.
func Between(lo, hi string) string {
	k, err := TryBetween(lo, hi)
	if err != nil {
		panic(err)
	}
	return k
}

// BetweenN is TryBetweenN for tests and known-valid inputs. It panics with an error wrapping ErrOrder, ErrAlphabet,
// ErrTooLong or ErrCount. Production reorder code MUST use TryBetweenN.
func BetweenN(lo, hi string, n int) []string {
	keys, err := TryBetweenN(lo, hi, n)
	if err != nil {
		panic(err)
	}
	return keys
}
