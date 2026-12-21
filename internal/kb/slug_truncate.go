package kb

import (
	"unicode"

	"golang.org/x/text/unicode/norm"
)

// TruncateSlug cuts the NFC slug s to at most max code points without a new dependency and without splitting a grapheme: it cuts at the last
// hyphen before the limit (a hyphen is never inside a grapheme); a single word longer than the limit is cut at the last cluster boundary
// within the limit. A boundary is never before a combining mark or joiner and never right after a virama, even with combining marks between it and the cut (any code point with combining class 9,
// so a Devanagari conjunct such as "क्षि" stays whole); when even the first cluster is longer than max (a tiny cap), the cut is the longest prefix that does not end in a virama or joiner.
// The URL-encoded length is not capped. The result has no trailing hyphen.
func TruncateSlug(s string, max int) string {
	r := []rune(s)
	if max < 1 || len(r) <= max {
		return trimDashes(s)
	}
	if r[max] == '-' {
		return trimDashes(string(r[:max]))
	}
	if i := lastDash(r[:max]); i > 0 {
		return trimDashes(string(r[:i]))
	}
	for end := max; end > 0; end-- {
		if clusterBoundary(r, end) {
			return trimDashes(string(r[:end]))
		}
	}
	end := max
	for end > 1 && (isExtender(r[end-1]) && !unicode.IsMark(r[end-1]) || isVirama(r[end-1]) || isJoiner(r[end-1])) {
		end--
	}
	return trimDashes(string(r[:end]))
}

// clusterBoundary reports whether a cut before r[i] (0 < i < len(r)) leaves whole clusters on both sides.
func clusterBoundary(r []rune, i int) bool {
	if i >= len(r) {
		return true
	}
	if isExtender(r[i]) || hangulJoins(r[i-1], r[i]) {
		return false
	}
	j := i - 1
	for j > 0 && unicode.IsMark(r[j]) && !isVirama(r[j]) {
		j--
	}
	return !isVirama(r[j]) && !isJoiner(r[j])
}

// hangulJoins reports whether a and b are one Hangul syllable block (UAX #29 GB6-GB8): L x (L|V|LV|LVT), (LV|V) x (V|T), (LVT|T) x T.
func hangulJoins(a, b rune) bool {
	ca, cb := hangulClass(a), hangulClass(b)
	switch {
	case ca == hangulL:
		return cb == hangulL || cb == hangulV || cb == hangulLV || cb == hangulLVT
	case ca == hangulLV || ca == hangulV:
		return cb == hangulV || cb == hangulT
	case ca == hangulLVT || ca == hangulT:
		return cb == hangulT
	}
	return false
}

const (
	hangulNone = iota
	hangulL
	hangulV
	hangulT
	hangulLV
	hangulLVT
)

func hangulClass(r rune) int {
	switch {
	case r >= 0x1100 && r <= 0x115F, r >= 0xA960 && r <= 0xA97C:
		return hangulL
	case r >= 0x1160 && r <= 0x11A7, r >= 0xD7B0 && r <= 0xD7C6:
		return hangulV
	case r >= 0x11A8 && r <= 0x11FF, r >= 0xD7CB && r <= 0xD7FB:
		return hangulT
	case r >= 0xAC00 && r <= 0xD7A3:
		if (r-0xAC00)%28 == 0 {
			return hangulLV
		}
		return hangulLVT
	}
	return hangulNone
}

func isVirama(r rune) bool { return norm.NFC.PropertiesString(string(r)).CCC() == 9 }

// isExtender reports a code point that cannot start a cluster: a combining mark or a zero-width joiner or non-joiner.
func isExtender(r rune) bool {
	return unicode.IsMark(r) || isJoiner(r)
}

func isJoiner(r rune) bool { return r == '\u200d' || r == '\u200c' }

func lastDash(r []rune) int {
	for i := len(r) - 1; i >= 0; i-- {
		if r[i] == '-' {
			return i
		}
	}
	return -1
}
