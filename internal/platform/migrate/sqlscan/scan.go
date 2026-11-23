package sqlscan

import (
	"fmt"
	"strings"
)

// Kind is the lexical class of a Token.
type Kind uint8

const (
	Word   Kind = iota + 1 // unquoted word, Text is lower case
	Ident                  // "quoted identifier", Text is the unescaped name
	String                 // '...' or E'...', Text is the body
	Dollar                 // $tag$...$tag$, Text is the body (never classified as SQL)
	Number
	Punct // one character
)

// Token is one lexical element; comments and whitespace are dropped.
type Token struct {
	Kind Kind
	Text string
	Line int
	Pos  int // byte offset in the source
}

// Is reports whether t is the unquoted keyword or word kw (lower case).
func (t Token) Is(kw string) bool { return t.Kind == Word && t.Text == kw }

// Stmt is one statement; Src is its text without the terminating semicolon.
type Stmt struct {
	Toks    []Token
	Src     string
	Line    int
	Section string // "", "up" or "down" from the last `-- +goose` marker before the statement
}

// Marker is a `-- +key: value` comment on its own line (`-- +goose Up` has Key "goose", Val "Up").
type Marker struct {
	Line     int
	Key, Val string
	Stmts    int // number of statements that precede it
}

// Result is the scan of one file.
type Result struct {
	Stmts   []Stmt
	Markers []Marker
}

type scanner struct {
	src     string
	i, line int
	res     Result
	cur     []Token
	start   int
	section string
	lineTok bool
}

// Scan splits src into statements and markers.
func Scan(src string) (Result, error) {
	s := &scanner{src: src, line: 1}
	for s.i < len(src) {
		if err := s.step(); err != nil {
			return Result{}, fmt.Errorf("sqlscan: line %d: %w", s.line, err)
		}
	}
	if err := s.flush(len(src)); err != nil {
		return Result{}, err
	}
	return s.res, nil
}

func (s *scanner) step() error {
	c := s.src[s.i]
	switch {
	case c == '\n':
		s.line++
		s.i++
		s.lineTok = false
	case c == ' ' || c == '\t' || c == '\r' || c == '\f' || c == '\v':
		s.i++
	case c == '-' && s.peek(1) == '-':
		return s.lineComment()
	case c == '/' && s.peek(1) == '*':
		return s.blockComment()
	case c == '\'':
		return s.quoted('\'', String, false, s.i)
	case c == '"':
		return s.quoted('"', Ident, false, s.i)
	case c == '$':
		return s.dollar()
	case identStart(c):
		return s.word()
	case c >= '0' && c <= '9':
		j := s.i
		for j < len(s.src) && (identPart(s.src[j]) || s.src[j] == '.') {
			j++
		}
		s.add(Number, s.src[s.i:j], j)
	case c == ';':
		return s.flushAt(s.i)
	case c == '\\' || c == 0:
		return fmt.Errorf("unsupported character %q (psql meta command or NUL)", c)
	default:
		s.add(Punct, string(c), s.i+1)
	}
	return nil
}

func (s *scanner) peek(n int) byte {
	if s.i+n < len(s.src) {
		return s.src[s.i+n]
	}
	return 0
}

func (s *scanner) add(k Kind, text string, next int) {
	s.addTok(k, text, s.line, next)
}

func (s *scanner) flushAt(end int) error {
	if err := s.flush(end); err != nil {
		return err
	}
	s.i = end + 1
	return nil
}

func (s *scanner) flush(end int) error {
	if len(s.cur) == 0 {
		return nil
	}
	s.res.Stmts = append(s.res.Stmts, Stmt{Toks: s.cur, Src: strings.TrimSpace(s.src[s.start:end]), Line: s.cur[0].Line, Section: s.section})
	s.cur = nil
	return nil
}
