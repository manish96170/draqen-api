package filter

import "unicode/utf8"

// wordSafe reports whether s lexes as one word token.
func wordSafe(s string) bool {
	if s == "" || !utf8.ValidString(s) {
		return false
	}
	for _, r := range s {
		if !isWChar(r) {
			return false
		}
	}
	return true
}

func quotable(s string) bool { return utf8.ValidString(s) }

func wordOrQuote(s string) string {
	if wordSafe(s) {
		return s
	}
	return quote(s)
}

// valueText renders one scalar value: numbers and booleans plain, strings bare when they lex as one word, otherwise quoted.
func valueText(v any) (string, bool) {
	switch t := v.(type) {
	case float64:
		return numText(t), true
	case bool:
		if t {
			return "true", true
		}
		return "false", true
	case string:
		if !quotable(t) {
			return "", false
		}
		return wordOrQuote(t), true
	}
	return "", false
}
