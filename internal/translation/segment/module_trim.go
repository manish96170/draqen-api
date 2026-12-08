package segment

import (
	"regexp"
	"sort"
	"strings"
	"unicode"
	"unicode/utf8"
)

// MaxURLBytes caps one URL (a proposal awaiting owner): a longer one fails the extraction with CodeURLTooLong instead
// of being cut, because the rest would reach the provider as text.
const MaxURLBytes = 8 << 10

// span is a byte range of a text that must not reach a provider.
type span struct{ s, e int }

// rule is one kind of protected text: a pattern, the trailing characters to give back, a length cap (0: none) and a
// check of the context of a match.
type rule struct {
	re   *regexp.Regexp
	trim string
	max  int
	ok   func(text string, s, e int, o Options) bool
}

func (r rule) spans(text string, o Options) ([]span, error) {
	var out []span
	ms := r.re.FindAllStringIndex(text, MaxScanTokens+1)
	if len(ms) > MaxScanTokens {
		return nil, &Error{Code: CodeTooLarge}
	}
	for _, m := range ms {
		if r.max > 0 && m[1]-m[0] > r.max {
			return nil, &Error{Code: CodeURLTooLong}
		}
		e := m[0] + len(trimTail(text[m[0]:m[1]], r.trim))
		if e > m[0] && (r.ok == nil || r.ok(text, m[0], e, o)) {
			out = append(out, span{m[0], e})
		}
	}
	return out, nil
}

func isWordRune(r rune) bool {
	return unicode.IsLetter(r) || unicode.IsDigit(r) || unicode.IsMark(r) || r == '_'
}

func isWordAt(s string, i int, before bool) bool {
	var r rune
	if before {
		r, _ = utf8.DecodeLastRuneInString(s[:i])
	} else {
		r, _ = utf8.DecodeRuneInString(s[i:])
	}
	return r != utf8.RuneError && isWordRune(r)
}

// trimTail gives back, in one pass from the end, the characters of set and the closing brackets that have no opening
// one in s (so "(a_(b))." keeps its brackets and "a)" loses one). The counts are made once: linear time.
func trimTail(s string, set string) string {
	out, _ := trimTailWork(s, set)
	return out
}

// trimTailWork is trimTail plus the work it did: bytes counted plus runes given back. Tests assert it stays linear.
func trimTailWork(s string, set string) (string, int) {
	work := 4 * len(s)
	open, closed := strings.Count(s, "("), strings.Count(s, ")")
	sOpen, sClosed := strings.Count(s, "["), strings.Count(s, "]")
	for len(s) > 0 {
		r, n := utf8.DecodeLastRuneInString(s)
		work++
		switch {
		case strings.ContainsRune(set, r):
		case r == ')' && closed > open:
			closed--
		case r == ']' && sClosed > sOpen:
			sClosed--
		default:
			return s, work
		}
		s = s[:len(s)-n]
	}
	return s, work
}

// disjoint keeps, left to right, the longest span at each start and drops the ones that overlap a kept span.
func disjoint(all []span) []span {
	sort.Slice(all, func(i, j int) bool {
		if all[i].s != all[j].s {
			return all[i].s < all[j].s
		}
		return all[i].e > all[j].e
	})
	out := all[:0]
	end := 0
	for _, sp := range all {
		if sp.s >= end {
			out = append(out, sp)
			end = sp.e
		}
	}
	return out
}
