// Package segment: token syntax of F24 8.3 and 8.4.
package segment

import (
	"errors"
	"regexp"
	"strconv"
	"strings"
)

// Mode is the markup mode of a provider (Caps.Markup).
type Mode uint8

const (
	Plain Mode = iota
	XML
)

// Kind is the token kind letter: protected atom, glossary term, run marker.
type Kind byte

const (
	KindProtected Kind = 'p'
	KindGlossary  Kind = 'g'
	KindRun       Kind = 'r'
)

// ErrBadToken is returned by Render for an unknown mode or kind or a negative id.
var ErrBadToken = errors.New("segment: bad token")

// Render returns the token text; for KindRun it is the opening marker.
func Render(m Mode, k Kind, n int) (string, error) {
	if n < 0 || (k != KindProtected && k != KindGlossary && k != KindRun) {
		return "", ErrBadToken
	}
	id := string(rune(k)) + strconv.Itoa(n)
	switch m {
	case Plain:
		return "\u27e6" + id + "\u27e7", nil
	case XML:
		if k == KindRun {
			return `<r id="` + id + `">`, nil
		}
		return `<x id="` + id + `"/>`, nil
	}
	return "", ErrBadToken
}

// RenderClose returns the closing marker of run n. XML mode has no id on it.
func RenderClose(m Mode, n int) string {
	if m == XML {
		return "</r>"
	}
	return "\u27e6/r" + strconv.Itoa(n) + "\u27e7"
}

var (
	escaper   = strings.NewReplacer("&", "&amp;", "<", "&lt;", ">", "&gt;")
	unescaper = strings.NewReplacer("&amp;", "&", "&lt;", "<", "&gt;", ">")
)

// EscapeText escapes & < > in XML mode; plain mode returns s unchanged.
func EscapeText(m Mode, s string) string {
	if m != XML {
		return s
	}
	return escaper.Replace(s)
}

// UnescapeText reverses EscapeText in one pass (so "&amp;lt;" gives "&lt;").
func UnescapeText(m Mode, s string) string {
	if m != XML {
		return s
	}
	return unescaper.Replace(s)
}

// Role tells what a scanned token is.
type Role uint8

const (
	Atom Role = iota
	Open
	Close
)

// Token is one token found by Scan (byte offsets). N is -1 without a number
// (XML "</r>") or on overflow. Valid is false for an overflowing number or a
// close of a kind other than r; callers must treat it as bad, never as text.
type Token struct {
	Start, End int
	Kind       Kind
	N          int
	Role       Role
	Valid      bool
}

// ID is the canonical id ("p3"); a close without a number gives "r".
func (t Token) ID() string {
	if t.N < 0 {
		return string(rune(t.Kind))
	}
	return string(rune(t.Kind)) + strconv.Itoa(t.N)
}

// tokenRe is the F24 8.4 pattern verbatim (RE2 \s, \d are ASCII; kind required).
var tokenRe = regexp.MustCompile(
	`\x{27e6}\s*(/?)\s*([gpr])\s*(\d+)\s*\x{27e7}|<x\s+id="([gp]\d+)"\s*/?>|<r\s+id="(r\d+)">|</r>`)

// Scan returns the tokens of s in order, non-overlapping.
func Scan(s string) []Token {
	var out []Token
	for _, m := range tokenRe.FindAllStringSubmatchIndex(s, -1) {
		t := Token{Start: m[0], End: m[1], N: -1, Valid: true}
		switch {
		case m[4] >= 0:
			t.Kind = Kind(s[m[4]])
			t.Role = Atom
			if t.Kind == KindRun {
				t.Role = Open
			}
			if m[3] > m[2] {
				t.Role = Close
			}
			t.setN(s[m[6]:m[7]])
		case m[8] >= 0:
			t.Kind, t.Role = Kind(s[m[8]]), Atom
			t.setN(s[m[8]+1 : m[9]])
		case m[10] >= 0:
			t.Kind, t.Role = KindRun, Open
			t.setN(s[m[10]+1 : m[11]])
		default:
			t.Kind, t.Role = KindRun, Close
		}
		if t.Role == Close && t.Kind != KindRun {
			t.Valid = false
		}
		out = append(out, t)
	}
	return out
}

func (t *Token) setN(digits string) {
	n, err := strconv.Atoi(digits)
	if err != nil {
		t.Valid = false
		return
	}
	t.N = n
}
