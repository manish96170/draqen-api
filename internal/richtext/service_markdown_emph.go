package richtext

import (
	"strings"
	"unicode"
	"unicode/utf8"
)

// mdPart is one inline piece: s is final Markdown for non-text nodes, and escaped text or a code span for text nodes, which
// assemble wraps in emphasis (m) and a link (link, already a safe destination).
type mdPart struct {
	s     string
	m     markSet
	link  string
	raw   string // the text of a code span
	table bool
}

// mergeCode joins neighbouring code spans (their backtick runs would fuse into one longer fence); the second span loses its
// other marks.
func mergeCode(parts []mdPart) []mdPart {
	var out []mdPart
	for _, p := range parts {
		if n := len(out); n > 0 && p.m.code && out[n-1].m.code && p.link == "" && out[n-1].link == "" {
			out[n-1].raw += p.raw
			out[n-1].s = codeSpan(out[n-1].raw, p.table)
			continue
		}
		out = append(out, p)
	}
	return out
}

func assemble(parts []mdPart) string {
	parts = mergeCode(parts)
	var b strings.Builder
	prev := '\n'
	for i, p := range parts {
		s := p.s
		if p.m.bold || p.m.italic || p.m.strike {
			s = wrapSafe(s, p, prev, firstRuneFrom(parts[i+1:]))
		}
		if p.link != "" {
			s = "[" + s + "](" + p.link + ")"
		}
		if r, _ := utf8.DecodeLastRuneInString(s); s != "" {
			prev = r
		}
		b.WriteString(s)
	}
	return b.String()
}

// firstRuneFrom is the first rune of what follows; a pending link or emphasis starts with punctuation, but the plain text is
// assumed so that the decision stays safe when that part drops its own marks.
func firstRuneFrom(parts []mdPart) rune {
	for _, p := range parts {
		if p.link != "" {
			return '['
		}
		if r, n := utf8.DecodeRuneInString(p.s); n > 0 {
			return r
		}
	}
	return '\n'
}

// wrapSafe puts the emphasis delimiters around the text, keeping blanks at both ends outside. CommonMark only lets a delimiter
// open (close) next to punctuation when whitespace or ASCII punctuation precedes (follows) it; where that cannot hold, the
// outermost mark is dropped (bold, then italic, then strike) so that the text never turns into literal delimiters.
func wrapSafe(s string, p mdPart, prev, next rune) string {
	core := strings.Trim(s, " \t\n")
	if core == "" {
		return s
	}
	i := strings.Index(s, core)
	lead, trail := s[:i], s[i+len(core):]
	if p.link != "" {
		prev, next = '[', ']'
	}
	if lead != "" {
		prev = ' '
	}
	if trail != "" {
		next = ' '
	}
	layers := layersOf(p.m, core)
	for len(layers) > 0 {
		inner := core
		for _, d := range layers[:len(layers)-1] {
			inner = d + inner + d
		}
		d := outerDelim(layers[len(layers)-1], prev)
		first, _ := utf8.DecodeRuneInString(inner)
		last, _ := utf8.DecodeLastRuneInString(inner)
		switch {
		case d == "", d[0] == '_' && !delimiterOK(next):
		case (punctuation(first) && !delimiterOK(prev)) || (punctuation(last) && !delimiterOK(next)):
		default:
			return lead + d + inner + d + trail
		}
		layers = layers[:len(layers)-1]
	}
	return s
}

// layersOf lists the delimiters from the innermost out. goldmark does not close a strike after an escaped tilde, so a text
// that ends in one is not struck.
func layersOf(m markSet, core string) []string {
	var out []string
	if m.strike && !strings.HasSuffix(core, "~") {
		out = append(out, "~~")
	}
	if m.italic {
		out = append(out, "*")
	}
	if m.bold {
		out = append(out, "**")
	}
	return out
}

// outerDelim avoids a delimiter run that merges with the previous one: after a "*" the underscore forms are used, after a "~"
// no strike is possible ("" drops it).
func outerDelim(d string, prev rune) string {
	switch {
	case d[0] == '~' && prev == '~':
		return ""
	case d[0] == '*' && prev == '*':
		return strings.ReplaceAll(d, "*", "_")
	}
	return d
}

// punctuation is deliberately broad (anything CommonMark versions may count as punctuation).
func punctuation(r rune) bool { return unicode.IsPunct(r) || unicode.IsSymbol(r) }

// delimiterOK accepts only what every parser agrees is whitespace or punctuation.
func delimiterOK(r rune) bool {
	return r < 0x80 && (unicode.IsSpace(r) || unicode.IsPunct(r) || unicode.IsSymbol(r))
}
