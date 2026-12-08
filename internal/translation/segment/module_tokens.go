// Token syntax of F24 8.3 and 8.4.

package segment

import (
	"errors"
	"strconv"
	"strings"
	"unicode"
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

var escaper = strings.NewReplacer("&", "&amp;", "<", "&lt;", ">", "&gt;")

// EscapeText escapes & < > in XML mode; plain mode returns s unchanged.
func EscapeText(m Mode, s string) string {
	if m != XML {
		return s
	}
	return escaper.Replace(s)
}

// UnescapeText reverses EscapeText in one pass (so "&amp;lt;" gives "&lt;"). It also decodes what providers return:
// &quot; &apos; and numeric references (&#39; &#x27;) of a valid code point. Any other reference is left as it is.
func UnescapeText(m Mode, s string) string {
	if m != XML || !strings.Contains(s, "&") {
		return s
	}
	var sb strings.Builder
	for i := 0; i < len(s); {
		if s[i] == '&' {
			if r, n, ok := entityAt(s[i:]); ok {
				sb.WriteString(r)
				i += n
				continue
			}
		}
		sb.WriteByte(s[i])
		i++
	}
	return sb.String()
}

var named = map[string]string{"amp": "&", "lt": "<", "gt": ">", "quot": `"`, "apos": "'"}

// entityAt decodes the reference at the start of s (s[0] is '&'): the text it stands for and its length.
func entityAt(s string) (string, int, bool) {
	end := strings.IndexByte(s, ';')
	if end < 2 || end > 10 {
		return "", 0, false
	}
	name := s[1:end]
	if r, ok := named[name]; ok {
		return r, end + 1, true
	}
	if name[0] != '#' {
		return "", 0, false
	}
	base, digits := 10, name[1:]
	if strings.HasPrefix(digits, "x") || strings.HasPrefix(digits, "X") {
		base, digits = 16, digits[1:]
	}
	v, err := strconv.ParseUint(digits, base, 32)
	if err != nil || v == 0 || v > unicode.MaxRune || (v >= 0xD800 && v <= 0xDFFF) {
		return "", 0, false
	}
	return string(rune(v)), end + 1, true
}
