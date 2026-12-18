package filter

import (
	"strings"
	"unicode"
	"unicode/utf8"
)

type tokKind int

const (
	tEOF tokKind = iota
	tLParen
	tRParen
	tComma
	tOp
	tWord
	tPhrase
	tNeg
	tOrSym
	tAndSym
	tErr
)

// token is one lexeme with its byte range; val is the unescaped content of a phrase.
type token struct {
	kind       tokKind
	s, val     string
	start, end int
}

const wordPunct = "_-.@/#*+"

var opTexts = []string{"!=", "!:", "<=", ">=", ":", "=", "<", ">"}

func isWChar(r rune) bool {
	return unicode.IsLetter(r) || unicode.IsNumber(r) || strings.ContainsRune(wordPunct, r)
}

type lexer struct {
	src   string
	pos   int
	prev  tokKind
	toks  []token
	diags []Diag
}

// lex splits src into tokens (tokens.json). It never fails: bad input becomes tErr tokens and diagnostics. A "-" is a negation except
// in a value slot (right after an operator or a comma), where it starts a word such as -2w.
func lex(src string) ([]token, []Diag) {
	l := &lexer{src: src}
	for l.pos < len(src) {
		l.step()
	}
	l.toks = append(l.toks, token{kind: tEOF, start: len(src), end: len(src)})
	return l.toks, l.diags
}

func (l *lexer) step() {
	r, w := utf8.DecodeRuneInString(l.src[l.pos:])
	rest := l.src[l.pos:]
	switch {
	case r == ' ' || r == '\t' || r == '\n':
		l.pos++
	case r == '(':
		l.emit(tLParen, 1)
	case r == ')':
		l.emit(tRParen, 1)
	case r == ',':
		l.emit(tComma, 1)
	case r == '"':
		l.phrase()
	case strings.HasPrefix(rest, "||"):
		l.emit(tOrSym, 2)
	case strings.HasPrefix(rest, "&&"):
		l.emit(tAndSym, 2)
	case r == '-' && l.prev != tOp && l.prev != tComma:
		l.emit(tNeg, 1)
	case isWChar(r):
		l.word()
	default:
		l.opOrBad(rest, w)
	}
}

func (l *lexer) emit(k tokKind, n int) {
	l.toks = append(l.toks, token{kind: k, s: l.src[l.pos : l.pos+n], start: l.pos, end: l.pos + n})
	l.pos += n
	l.prev = k
}

func (l *lexer) opOrBad(rest string, w int) {
	for _, o := range opTexts {
		if strings.HasPrefix(rest, o) {
			l.emit(tOp, len(o))
			return
		}
	}
	l.diags = append(l.diags, qdiag(QLUnexpectedToken, l.pos, l.pos+w, "unexpected character "+rest[:w], "token", rest[:w]))
	l.emit(tErr, w)
}

func (l *lexer) word() {
	start := l.pos
	for l.pos < len(l.src) {
		r, w := utf8.DecodeRuneInString(l.src[l.pos:])
		if !isWChar(r) {
			break
		}
		l.pos += w
	}
	l.toks = append(l.toks, token{kind: tWord, s: l.src[start:l.pos], start: start, end: l.pos})
	l.prev = tWord
}

// phrase reads a quoted string with the escapes \" and \\. An unterminated string yields a diagnostic and a token to the end of input.
func (l *lexer) phrase() {
	start := l.pos
	l.pos++
	var b strings.Builder
	for l.pos < len(l.src) {
		c := l.src[l.pos]
		switch {
		case c == '"':
			l.pos++
			l.addPhrase(start, b.String())
			return
		case c == '\\' && l.pos+1 < len(l.src) && (l.src[l.pos+1] == '"' || l.src[l.pos+1] == '\\'):
			b.WriteByte(l.src[l.pos+1])
			l.pos += 2
		case c == '\\':
			l.diags = append(l.diags, qdiag(QLUnexpectedToken, l.pos, l.pos+1, "unknown escape sequence").withHint(`use \" or \\ inside a quoted string`))
			b.WriteByte(c)
			l.pos++
		default:
			b.WriteByte(c)
			l.pos++
		}
	}
	l.diags = append(l.diags, qdiag(QLUnterminatedString, start, len(l.src), "the quoted string is not closed").withHint(`add a closing "`))
	l.addPhrase(start, b.String())
}

func (l *lexer) addPhrase(start int, val string) {
	l.toks = append(l.toks, token{kind: tPhrase, s: l.src[start:l.pos], val: val, start: start, end: l.pos})
	l.prev = tPhrase
}
