package main

import "strings"

// blockComment measures a (nested) block comment at the start of s.
func blockComment(s string) (n, lines int, closed bool) {
	depth := 0
	for n < len(s) {
		switch {
		case strings.HasPrefix(s[n:], "/*"):
			depth++
			n += 2
		case strings.HasPrefix(s[n:], "*/"):
			depth--
			n += 2
			if depth == 0 {
				return n, lines, true
			}
		default:
			if s[n] == '\n' {
				lines++
			}
			n++
		}
	}
	return n, lines, false
}

// stringLit measures a '...' or E'...' literal (doubled quotes, and backslash escapes for E strings) at the start of s.
func stringLit(s string) (n, lines int, closed bool) {
	esc := s[0] != '\''
	n = 1
	if esc {
		n = 2
	}
	for n < len(s) {
		switch {
		case esc && s[n] == '\\':
			n++
		case s[n] == '\'' && n+1 < len(s) && s[n+1] == '\'':
			n++
		case s[n] == '\'':
			return n + 1, lines, true
		case s[n] == '\n':
			lines++
		}
		n++
	}
	return n, lines, false
}

// quotedIdent reads "..." with "" as an escaped quote; text has the quotes removed.
func quotedIdent(s string) (text string, n int, closed bool) {
	var b strings.Builder
	for j := 1; j < len(s); j++ {
		if s[j] == '"' {
			if j+1 < len(s) && s[j+1] == '"' {
				j++
			} else {
				return b.String(), j + 1, true
			}
		}
		b.WriteByte(s[j])
	}
	return "", len(s), false
}

// dollar recognises $tag$ ... $tag$; n is the consumed length, or -1 when the quote is opened and never closed.
func dollar(s string) (tag, body string, n int, found bool) {
	j := 1
	for j < len(s) && (isWordPart(s[j]) && s[j] != '$') {
		j++
	}
	if j >= len(s) || s[j] != '$' || (j > 1 && !isWordStart(s[1])) {
		return "", "", 0, false
	}
	tag = s[:j+1]
	end := strings.Index(s[j+1:], tag)
	if end < 0 {
		return "", "", -1, false
	}
	return tag, s[j+1 : j+1+end], j + 1 + end + len(tag), true
}

func btoi(b bool) int {
	if b {
		return 1
	}
	return 0
}

// dollarOrParam reads a $tag$...$tag$ quote or a $1 parameter at the start of s. A dollar-quote line count covers its tag lines too.
func dollarOrParam(s string, line int) (token, int, bool) {
	if _, body, n, found := dollar(s); found {
		return token{tDollar, body, line}, n, true
	} else if n < 0 {
		return token{}, 0, false
	}
	j := 1
	for j < len(s) && s[j] >= '0' && s[j] <= '9' {
		j++
	}
	return token{tOther, s[:j], line}, j, true
}
