package segment

import (
	"regexp"
	"strings"
	"unicode/utf8"
)

// Patterns of F24 RULE-16, all RE2 (linear time) and Unicode-aware: a letter, digit or mark of any script is part of a
// handle, a hashtag, an e-mail address or a URL. A URL ends at white space (Unicode White_Space, \p{Z} and NEL), at
// one of < > " { } | \ ^ ` (RFC 3986 excludes them), at the token brackets, and at the CJK sentence marks
// 。、，！？；）」, so the text after a "|" is translated. Word boundaries are checked in code: RE2 \b is ASCII only.
const (
	word    = `\p{L}\p{M}\p{N}`
	urlStop = "\\s\\p{Z}\\x{85}<>\"{}|\\\\^`\\x{27e6}\\x{27e7}\\x{3001}\\x{3002}\\x{ff0c}\\x{ff01}\\x{ff1f}\\x{ff1b}\\x{ff09}\\x{300d}"
	urlTail = ".,;:!?'\"\u2026"
)

var (
	urlRe    = regexp.MustCompile(`(?i)(?:https?://|www\.|mailto:)[^` + urlStop + `]+`)
	emailRe  = regexp.MustCompile(`[` + word + `._%+\-]+@[` + word + `\-]+(?:\.[` + word + `\-]+)+`)
	keyRe    = regexp.MustCompile(`[A-Z][A-Z0-9]{1,9}-[0-9]{1,9}`)
	handleRe = regexp.MustCompile(`@[\p{L}\p{N}_][` + word + `_.\-]*`)
	chanRe   = regexp.MustCompile(`#[\p{L}\p{N}_][` + word + `_\-]*`)
	shortRe  = regexp.MustCompile(`:[a-z][a-z0-9_+\-]{1,31}:`)
	xmlTokRe = regexp.MustCompile(`<x\s+id="[gp]\d+"\s*/?>|<r\s+id="r\d+">|</r>`)
)

func (o Options) knownKey(key string) bool {
	_, ok := o.TeamKeys[key[:strings.IndexByte(key, '-')]]
	return ok
}

func freeBefore(text string, s, _ int, _ Options) bool { return !isWordAt(text, s, true) }

func freeAround(text string, s, e int, _ Options) bool {
	return !isWordAt(text, s, true) && !isWordAt(text, e, false)
}

var rules = []rule{
	{re: xmlTokRe},
	{re: urlRe, trim: urlTail, max: MaxURLBytes},
	{re: emailRe},
	{re: keyRe, ok: func(text string, s, e int, o Options) bool {
		return freeAround(text, s, e, o) && o.knownKey(text[s:e])
	}},
	{re: handleRe, trim: ".-", ok: freeBefore},
	{re: chanRe, trim: "-", ok: freeBefore},
	{re: shortRe, ok: freeAround},
}

// protectedSpans returns the non-overlapping spans of text to keep out of the provider payload, in order. The literal
// brackets of the token syntax are always spans, so a token can never be forged by the text of a document. It fails
// with CodeURLTooLong for a URL longer than MaxURLBytes.
func protectedSpans(text string, o Options) ([]span, error) {
	var all []span
	for i, r := range text {
		if r == '\u27e6' || r == '\u27e7' {
			all = append(all, span{i, i + utf8.RuneLen(r)})
		}
	}
	for _, r := range rules {
		sp, err := r.spans(text, o)
		if err != nil {
			return nil, err
		}
		all = append(all, sp...)
	}
	return disjoint(all), nil
}
