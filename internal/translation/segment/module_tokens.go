// Package segment: token syntax of F24 8.3 and 8.4.
package segment

import (
	"errors"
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
