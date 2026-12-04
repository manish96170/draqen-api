package segment

import (
	"errors"
	"regexp"
	"strconv"
)

// Scan limits (proposals awaiting owner, O4): F24 RULE-18 bounds the source
// of a call, not what a provider returns, so the scanner bounds its own input.
const (
	MaxScanBytes  = 1 << 20
	MaxScanTokens = 10000
)

// Errors returned by Scan; the caller must fail the segment, never validate a
// partial token list.
var (
	ErrScanTooLarge   = errors.New("segment: text exceeds MaxScanBytes")
	ErrScanTooManyTok = errors.New("segment: more than MaxScanTokens tokens")
)

// Role tells what a scanned token is.
type Role uint8

const (
	Atom Role = iota
	Open
	Close
)

// Token is one token found by Scan (byte offsets). N is -1 without a number
// (XML "</r>") or on overflow. Kind is 0 for a kindless plain form. Valid is
// false for an overflowing number, a close of a kind other than r, or a
// kindless form; callers must treat it as bad, never as text.
type Token struct {
	Start, End int
	Kind       Kind
	N          int
	Role       Role
	Valid      bool
}

// ID is the canonical id ("p3"); a close without a number gives "r", a kindless
// form "?7".
func (t Token) ID() string {
	k := "?"
	if t.Kind != 0 {
		k = string(rune(t.Kind))
	}
	if t.N < 0 {
		return k
	}
	return k + strconv.Itoa(t.N)
}

// tokenRe is the F24 8.4 pattern. Deviations, all towards detecting more:
// case is tolerated inside plain tokens (RULE-13) and a kindless plain form
// is matched so it can be reported invalid. RE2 \s and \d are ASCII only.
var tokenRe = regexp.MustCompile(
	`(?i:\x{27e6}\s*(/?)\s*([gpr]?)\s*(\d+)\s*\x{27e7})|<x\s+id="([gp]\d+)"\s*/?>|<r\s+id="(r\d+)">|</r>`)

// Scan returns the tokens of s in order, non-overlapping. It fails with
// ErrScanTooLarge or ErrScanTooManyTok instead of scanning hostile input.
func Scan(s string) ([]Token, error) {
	if len(s) > MaxScanBytes {
		return nil, ErrScanTooLarge
	}
	ms := tokenRe.FindAllStringSubmatchIndex(s, MaxScanTokens+1)
	if len(ms) > MaxScanTokens {
		return nil, ErrScanTooManyTok
	}
	out := make([]Token, 0, len(ms))
	for _, m := range ms {
		out = append(out, build(s, m))
	}
	return out, nil
}

func build(s string, m []int) Token {
	t := Token{Start: m[0], End: m[1], N: -1, Valid: true}
	switch {
	case m[6] >= 0:
		t.Role = Atom
		if m[5] > m[4] {
			t.Kind = Kind(lower(s[m[4]]))
		} else {
			t.Valid = false
		}
		if t.Kind == KindRun {
			t.Role = Open
		}
		if m[3] > m[2] {
			t.Role = Close
		}
		t.setN(s[m[6]:m[7]])
	case m[8] >= 0:
		t.Kind, t.Role = Kind(s[m[8]]), Atom
		t.setN(s[m[8]+1 : m[9]])
	case m[10] >= 0:
		t.Kind, t.Role = KindRun, Open
		t.setN(s[m[10]+1 : m[11]])
	default:
		t.Kind, t.Role = KindRun, Close
	}
	if t.Role == Close && t.Kind != KindRun {
		t.Valid = false
	}
	return t
}

func lower(b byte) byte {
	if b >= 'A' && b <= 'Z' {
		return b + 32
	}
	return b
}

func (t *Token) setN(digits string) {
	n, err := strconv.Atoi(digits)
	if err != nil {
		t.Valid = false
		return
	}
	t.N = n
}
