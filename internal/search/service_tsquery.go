package search

import (
	"regexp"
	"strings"
	"unicode"
	"unicode/utf8"

	"golang.org/x/text/unicode/norm"
)

var searchToken = regexp.MustCompile(`[\p{L}\p{N}_]+`)

// TSQuery is a sanitised tsquery expression. Its Text is always passed as a
// parameter to to_tsquery; raw request text is never SQL.
type TSQuery struct{ Text string }

// BuildTSQuery uses the documented simple-config tokenisation. Separators and
// tsquery operators are discarded rather than escaped, so user punctuation can
// never become a tsquery operator.
func BuildTSQuery(raw string, quick bool) (TSQuery, error) {
	if len(raw) > 500 {
		return TSQuery{}, ErrQueryTooLong
	}
	words := searchToken.FindAllString(norm.NFC.String(raw), -1)
	if len(words) == 0 {
		return TSQuery{}, ErrEmptyQuery
	}
	if len(words) > 12 {
		return TSQuery{}, ErrTooManyTerms
	}
	prefix := quick || !endsSpace(raw)
	parts := make([]string, len(words))
	for i, word := range words {
		parts[i] = "'" + strings.ToLower(word) + "'"
	}
	if prefix {
		parts[len(parts)-1] += ":*"
	}
	return TSQuery{Text: strings.Join(parts, " & ")}, nil
}

func endsSpace(s string) bool {
	if s == "" {
		return false
	}
	r, _ := utf8.DecodeLastRuneInString(s)
	return unicode.IsSpace(r)
}
