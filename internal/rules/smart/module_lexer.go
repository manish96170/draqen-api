package smart

import "strings"

type tokKind uint8

const (
	tText tokKind = iota
	tEscaped
	tOpen
	tClose
	tIdent
	tNumber
	tString
	tDot
	tLBrack
	tRBrack
	tPipe
	tColon
	tEOF
)

type token struct {
	kind     tokKind
	pos, end int
	text     string
}

func isLetter(c byte) bool { return c >= 'a' && c <= 'z' || c >= 'A' && c <= 'Z' }
func isDigit(c byte) bool  { return c >= '0' && c <= '9' }
func isSpace(c byte) bool  { return c == ' ' || c == '\t' || c == '\n' || c == '\r' }

// nextMarker returns the offset of the next "{{" or "\{{" at or after i, or len(src).
func nextMarker(src string, i int) int {
	for k := i; k < len(src); k++ {
		if src[k] == '{' && k+1 < len(src) && src[k+1] == '{' {
			return k
		}
		if src[k] == '\\' && strings.HasPrefix(src[k+1:], "{{") {
			return k
		}
	}
	return len(src)
}

// lex splits a template into text, escapes and expression tokens. Whitespace inside an expression is skipped;
// the parser uses token offsets to forbid it where the grammar has none.
func lex(src string) ([]token, error) {
	var out []token
	for i := 0; i < len(src); {
		j := nextMarker(src, i)
		if j > i {
			out = append(out, token{tText, i, j, src[i:j]})
		}
		if i = j; i >= len(src) {
			break
		}
		if src[i] == '\\' {
			out = append(out, token{tEscaped, i, i + 3, "{{"})
			i += 3
			continue
		}
		out = append(out, token{tOpen, i, i + 2, "{{"})
		var err error
		if out, i, err = lexExpr(src, i+2, out); err != nil {
			return nil, err
		}
	}
	return append(out, token{tEOF, len(src), len(src), ""}), nil
}

func lexExpr(src string, i int, out []token) ([]token, int, error) {
	for i < len(src) {
		c := src[i]
		switch {
		case isSpace(c):
			i++
		case c == '}':
			if i+1 >= len(src) || src[i+1] != '}' {
				return nil, 0, errAt(CodeSyntax, i, "single } inside an expression")
			}
			return append(out, token{tClose, i, i + 2, "}}"}), i + 2, nil
		case isLetter(c):
			j := i + 1
			for j < len(src) && (isLetter(src[j]) || isDigit(src[j]) || src[j] == '_') {
				j++
			}
			if j-i > MaxIdentLen {
				return nil, 0, errAt(CodeLimit, i, "name longer than %d bytes", MaxIdentLen)
			}
			out, i = append(out, token{tIdent, i, j, src[i:j]}), j
		case isDigit(c) || c == '-':
			j, err := lexNumber(src, i)
			if err != nil {
				return nil, 0, err
			}
			out, i = append(out, token{tNumber, i, j, src[i:j]}), j
		case c == '"':
			s, j, err := lexString(src, i)
			if err != nil {
				return nil, 0, err
			}
			out, i = append(out, token{tString, i, j, s}), j
		default:
			k, ok := punct[c]
			if !ok {
				return nil, 0, errAt(CodeSyntax, i, "unexpected character %q", c)
			}
			out, i = append(out, token{k, i, i + 1, string(c)}), i+1
		}
	}
	return nil, 0, errAt(CodeSyntax, len(src), "unterminated expression")
}

var punct = map[byte]tokKind{'.': tDot, '[': tLBrack, ']': tRBrack, '|': tPipe, ':': tColon}
