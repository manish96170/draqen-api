package main

import "strings"

type tokKind int

const (
	tWord   tokKind = iota // unquoted identifier or keyword, lower-cased
	tQuote                 // "quoted identifier", quotes removed, case kept
	tStr                   // string literal; text holds the body for dollar quotes
	tOther                 // number, parameter or punctuation
	tDollar                // dollar-quoted body: text is the inner SQL
)

type token struct {
	kind tokKind
	text string
	line int
}

func isWordStart(c byte) bool {
	return c == '_' || c >= 'a' && c <= 'z' || c >= 'A' && c <= 'Z' || c >= 0x80
}
func isWordPart(c byte) bool { return isWordStart(c) || c >= '0' && c <= '9' || c == '$' }

// lex tokenizes PostgreSQL text respecting comments (nested), strings, E-strings, quoted identifiers and dollar quotes. ok is false when
// the text ends inside one of them, so the caller can refuse to classify it.
func lex(s string) (toks []token, ok bool) {
	line := 1
	for i := 0; i < len(s); {
		c := s[i]
		switch {
		case c == '\n':
			line++
			i++
		case c == ' ' || c == '\t' || c == '\r' || c == '\f':
			i++
		case c == '-' && strings.HasPrefix(s[i:], "--"):
			i += strings.IndexByte(s[i:]+"\n", '\n')
		case c == '/' && strings.HasPrefix(s[i:], "/*"):
			n, lines, closed := blockComment(s[i:])
			if !closed {
				return toks, false
			}
			i += n
			line += lines
		case c == '\'' || (c == 'E' || c == 'e') && i+1 < len(s) && s[i+1] == '\'':
			n, lines, closed := stringLit(s[i:])
			if !closed {
				return toks, false
			}
			toks = append(toks, token{tStr, s[i : i+n], line})
			i += n
			line += lines
		case c == '"':
			text, n, closed := quotedIdent(s[i:])
			if !closed {
				return toks, false
			}
			toks = append(toks, token{tQuote, text, line})
			i += n
		case c == '$':
			t, n, ok := dollarOrParam(s[i:], line)
			if !ok {
				return toks, false
			}
			toks = append(toks, t)
			line += strings.Count(t.text, "\n") * btoi(t.kind == tDollar)
			i += n
		case isWordStart(c):
			j := i
			for j < len(s) && isWordPart(s[j]) {
				j++
			}
			toks = append(toks, token{tWord, strings.ToLower(s[i:j]), line})
			i = j
		default:
			toks = append(toks, token{tOther, string(c), line})
			i++
		}
	}
	return toks, true
}
