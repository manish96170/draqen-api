package glossary

import (
	"strings"
	"unicode"

	"golang.org/x/text/unicode/norm"
)

// normalizeWithMap is the reference matching normalisation of F24 8.4.
//
// Reading of "unicode.SimpleFold-lowercase(NFKC(r))" (open question O1):
// per input rune r, NFKC(r) is computed on that rune alone; every rune n of
// the result is replaced by fold(n): the representative of its unicode.SimpleFold
// orbit (smallest rune, a non-mark preferred over a mark) mapped with
// unicode.ToLower. Two runes that strings.EqualFold treats as equal therefore
// normalise alike (final sigma joins sigma, Kelvin sign joins k, U+0345 joins
// iota); the sharp s stays itself, Turkish dotted I gives i and dotless i is
// itself. No locale, no full (multi-rune) case folding. White space after NFKC
// becomes one space and runs collapse.
//
// toOrig[i] is the index, counted in runes of s, of the input rune that
// produced norm[i] (the first one for a collapsed run). It is in range and
// non-decreasing. Invalid UTF-8 bytes read as U+FFFD, one rune per byte.
func normalizeWithMap(s string) (normRunes []rune, toOrig []int) {
	normRunes = make([]rune, 0, len(s))
	toOrig = make([]int, 0, len(s))
	prevSpace := false
	i := 0
	for _, r := range s {
		for _, n := range norm.NFKC.String(string(r)) {
			if unicode.IsSpace(n) {
				if !prevSpace {
					normRunes = append(normRunes, ' ')
					toOrig = append(toOrig, i)
				}
				prevSpace = true
				continue
			}
			prevSpace = false
			normRunes = append(normRunes, fold(n))
			toOrig = append(toOrig, i)
		}
		i++
	}
	return normRunes, toOrig
}

// Normalize returns the normalised form of s as a string. It is the function
// behind term_normalized, shared by matching and by the entry save path.
func Normalize(s string) string {
	n, _ := normalizeWithMap(s)
	var b strings.Builder
	b.Grow(len(n))
	for _, r := range n {
		b.WriteRune(r)
	}
	return b.String()
}

func fold(r rune) rune {
	best := r
	for f := unicode.SimpleFold(r); f != r; f = unicode.SimpleFold(f) {
		if unicode.IsMark(best) == unicode.IsMark(f) && f < best || unicode.IsMark(best) && !unicode.IsMark(f) {
			best = f
		}
	}
	return unicode.ToLower(best)
}
