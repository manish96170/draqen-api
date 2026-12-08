package segment

import (
	"regexp"
	"sort"
	"strings"
	"unicode"
	"unicode/utf8"
)

// span is a byte range of a text that must not reach a provider.
type span struct{ s, e int }

// Patterns of F24 RULE-16, all RE2 (linear time). Word boundaries are checked in code: RE2 \b is ASCII only.
var (
	urlRe    = regexp.MustCompile(`(?i)(?:https?://|www\.|mailto:)[a-z0-9\-._~:/?#\[\]@!$&'()*+,;=%]+`)
	emailRe  = regexp.MustCompile(`[A-Za-z0-9._%+\-]+@[A-Za-z0-9\-]+(?:\.[A-Za-z0-9\-]+)+`)
	keyRe    = regexp.MustCompile(`[A-Z][A-Z0-9]{1,9}-[0-9]{1,9}`)
	handleRe = regexp.MustCompile(`@[A-Za-z0-9_][A-Za-z0-9_.\-]*`)
	chanRe   = regexp.MustCompile(`#[A-Za-z0-9_][A-Za-z0-9_\-]*`)
	shortRe  = regexp.MustCompile(`:[a-z][a-z0-9_+\-]{1,31}:`)
	xmlTokRe = regexp.MustCompile(`<x\s+id="[gp]\d+"\s*/?>|<r\s+id="r\d+">|</r>`)
)

func isWordAt(s string, i int, before bool) bool {
	var r rune
	if before {
		r, _ = utf8.DecodeLastRuneInString(s[:i])
	} else {
		r, _ = utf8.DecodeRuneInString(s[i:])
	}
	return r != utf8.RuneError && (unicode.IsLetter(r) || unicode.IsDigit(r) || r == '_')
}

// trimTail removes sentence punctuation and unbalanced closing brackets from the end of a URL or a handle.
func trimTail(s string, set string) string {
	for len(s) > 0 {
		c := s[len(s)-1]
		switch {
		case strings.IndexByte(set, c) >= 0:
		case c == ')' && strings.Count(s, ")") > strings.Count(s, "("):
		case c == ']' && strings.Count(s, "]") > strings.Count(s, "["):
		default:
			return s
		}
		s = s[:len(s)-1]
	}
	return s
}

func matches(re *regexp.Regexp, text, trim string, ok func(s, e int) bool) []span {
	var out []span
	for _, m := range re.FindAllStringIndex(text, -1) {
		e := m[0] + len(trimTail(text[m[0]:m[1]], trim))
		if e > m[0] && ok(m[0], e) {
			out = append(out, span{m[0], e})
		}
	}
	return out
}

func (o Options) knownKey(key string) bool {
	_, ok := o.TeamKeys[key[:strings.IndexByte(key, '-')]]
	return ok
}

// protectedSpans returns the non-overlapping spans of text to keep out of the provider payload, in order. The literal
// brackets of the token syntax are always spans, so a token can never be forged by the text of a document.
func protectedSpans(text string, o Options) []span {
	var all []span
	for i, r := range text {
		if r == '\u27e6' || r == '\u27e7' {
			all = append(all, span{i, i + utf8.RuneLen(r)})
		}
	}
	all = append(all, matches(xmlTokRe, text, "", func(int, int) bool { return true })...)
	all = append(all, matches(urlRe, text, ".,;:!?'\"", func(int, int) bool { return true })...)
	all = append(all, matches(emailRe, text, "", func(int, int) bool { return true })...)
	all = append(all, matches(keyRe, text, "", func(s, e int) bool {
		return !isWordAt(text, s, true) && !isWordAt(text, e, false) && o.knownKey(text[s:e])
	})...)
	all = append(all, matches(handleRe, text, ".-", func(s, _ int) bool { return !isWordAt(text, s, true) })...)
	all = append(all, matches(chanRe, text, "-", func(s, _ int) bool { return !isWordAt(text, s, true) })...)
	all = append(all, matches(shortRe, text, "", func(s, e int) bool {
		return !isWordAt(text, s, true) && !isWordAt(text, e, false)
	})...)
	return disjoint(all)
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
