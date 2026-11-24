package main

import "strings"

// tok is one SQL token: 'w' a word or identifier (lowercased unless quoted), 'q' a quoted identifier, 'p' punctuation or a parameter, 'l' a literal.
type tok struct {
	s string
	k byte
}

func isWordByte(c byte) bool {
	return c == '_' || c >= '0' && c <= '9' || c >= 'a' && c <= 'z' || c >= 'A' && c <= 'Z' || c >= 0x80
}

// lex splits SQL into tokens; comments and whitespace vanish and the content of string literals and dollar quotes is never read as SQL.
func lex(sql string) []tok {
	var out []tok
	for i := 0; i < len(sql); {
		c := sql[i]
		switch {
		case c == ' ' || c == '\t' || c == '\n' || c == '\r' || c == '\f':
			i++
		case c == '-' && strings.HasPrefix(sql[i:], "--"):
			for i < len(sql) && sql[i] != '\n' {
				i++
			}
		case c == '/' && strings.HasPrefix(sql[i:], "/*"):
			i = skipBlock(sql, i)
		case c == '\'':
			i = skipQuoted(sql, i, '\'')
			out = append(out, tok{"", 'l'})
		case c == '"':
			j := skipQuoted(sql, i, '"')
			out = append(out, tok{strings.ReplaceAll(sql[i+1:max(i+1, j-1)], `""`, `"`), 'q'})
			i = j
		case c == '$':
			j := i + 1
			for j < len(sql) && isWordByte(sql[j]) {
				j++
			}
			if j < len(sql) && sql[j] == '$' && (j == i+1 || sql[i+1] < '0' || sql[i+1] > '9') {
				tag := sql[i : j+1]
				if e := strings.Index(sql[j+1:], tag); e >= 0 {
					i = j + 1 + e + len(tag)
				} else {
					i = len(sql)
				}
				out = append(out, tok{"", 'l'})
				continue
			}
			out = append(out, tok{sql[i:j], 'p'})
			i = j
		case isWordByte(c):
			j := i
			for j < len(sql) && (isWordByte(sql[j]) || sql[j] == '$') {
				j++
			}
			out = append(out, tok{strings.ToLower(sql[i:j]), 'w'})
			i = j
		default:
			out = append(out, tok{string(c), 'p'})
			i++
		}
	}
	return out
}

func skipBlock(s string, i int) int {
	depth := 0
	for i < len(s) {
		switch {
		case strings.HasPrefix(s[i:], "/*"):
			depth, i = depth+1, i+2
		case strings.HasPrefix(s[i:], "*/"):
			depth, i = depth-1, i+2
			if depth == 0 {
				return i
			}
		default:
			i++
		}
	}
	return i
}

func skipQuoted(s string, i int, q byte) int {
	for i++; i < len(s); i++ {
		if s[i] == q {
			if i+1 < len(s) && s[i+1] == q {
				i++
				continue
			}
			return i + 1
		}
	}
	return i
}
