package richtext

import (
	"strconv"
	"strings"
	"unicode"
)

// mdEscape backslash-escapes the characters that can start inline syntax and, at the start of a line, the block markers
// (#, +, -, =, "1." and "1)", leading blanks).
func mdEscape(s string, atStart, flat bool) string {
	var b strings.Builder
	for i, ln := range strings.Split(s, "\n") {
		if i > 0 {
			b.WriteString(map[bool]string{false: "\n", true: " "}[flat])
			atStart = !flat
		}
		b.WriteString(escLine(ln, atStart))
	}
	out := b.String()
	if strings.HasSuffix(out, "!") {
		out = out[:len(out)-1] + `\!`
	}
	return out
}

func escLine(ln string, atStart bool) string {
	var b strings.Builder
	rest := ln
	if atStart && ln != "" {
		rest = lineStart(&b, ln)
	}
	for i, r := range rest {
		if strings.ContainsRune("\\`*_[]<>&~|@", r) || autolinkTrigger(rest, i) {
			b.WriteByte('\\')
		}
		b.WriteRune(r)
	}
	return b.String()
}

// autolinkTrigger reports the characters that would let a GFM renderer linkify plain text: the dot of "www." and the first
// slash of "://" (the "@" of an address is escaped with the other specials). The backslash escape is valid CommonMark.
func autolinkTrigger(s string, i int) bool {
	switch s[i] {
	case '.':
		return i >= 3 && strings.EqualFold(s[i-3:i], "www")
	case '/':
		return i >= 1 && s[i-1] == ':' && strings.HasPrefix(s[i:], "//")
	}
	return false
}

// lineStart writes the escaped block marker at the start of ln and returns the unprocessed rest.
func lineStart(b *strings.Builder, ln string) string {
	switch ln[0] {
	case ' ', '\t':
		if strings.TrimSpace(ln) == "" {
			return ""
		}
		b.WriteString(map[byte]string{' ': "&#32;", '\t': "&#9;"}[ln[0]])
		return ln[1:]
	case '#', '+', '-', '=', ':':
		b.WriteByte('\\')
		b.WriteByte(ln[0])
		return ln[1:]
	}
	n := 0
	for n < len(ln) && unicode.IsDigit(rune(ln[n])) && ln[n] < 0x80 {
		n++
	}
	if n > 0 && n < len(ln) && (ln[n] == '.' || ln[n] == ')') {
		b.WriteString(ln[:n] + `\` + ln[n:n+1])
		return ln[n+1:]
	}
	return ln
}

// mdDest makes a validated URL safe inside the parentheses of an inline link: blanks, brackets, quotes and backslashes are
// percent-encoded and & becomes an entity so that a literal "&amp;" in the URL survives.
func mdDest(u string) string {
	var b strings.Builder
	for _, r := range u {
		switch {
		case r == '&':
			b.WriteString("&amp;")
		case r < 0x80 && strings.ContainsRune(" ()<>[]\"\\`|", r) || r < 0x20:
			b.WriteString("%" + strings.ToUpper(strconv.FormatInt(int64(r), 16)))
		default:
			b.WriteRune(r)
		}
	}
	return b.String()
}
