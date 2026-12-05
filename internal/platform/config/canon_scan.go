package config

import (
	"bytes"
	"fmt"
	"strconv"
	"unicode/utf16"
)

// scanStrings walks the raw text: jsonb refuses \u0000 and unpaired surrogate escapes, which Go's decoder would silently turn into U+FFFD.
func scanStrings(doc []byte) (extra int, err error) {
	in := false
	for i := 0; i < len(doc); i++ {
		c := doc[i]
		switch {
		case !in && c == '"':
			in = true
		case !in && (c == ':' || c == ','):
			extra++
		case in && c == '"':
			in = false
		case in && c == '\\':
			i++
			if doc[i] != 'u' {
				continue
			}
			var n int
			if n, err = unicodeEscape(doc, i+1); err != nil {
				return 0, err
			}
			i += n
		}
	}
	return extra, nil
}

func hex4(doc []byte, at int) (rune, bool) {
	if at+4 > len(doc) {
		return 0, false
	}
	v, err := strconv.ParseUint(string(doc[at:at+4]), 16, 16)
	return rune(uint16(v)), err == nil
}

// unicodeEscape checks the escape whose four digits start at at and returns how many bytes after the 'u' it used.
func unicodeEscape(doc []byte, at int) (int, error) {
	r, ok := hex4(doc, at)
	switch {
	case !ok:
		return 0, bad("bad \\u escape")
	case r == 0:
		return 0, bad("\\u0000 cannot be stored")
	case utf16.IsSurrogate(r) && r >= 0xdc00:
		return 0, bad("unpaired low surrogate")
	case r >= 0xd800 && r < 0xdc00:
		lo, ok := hex4(doc, at+6)
		if at+6 > len(doc) || doc[at+4] != '\\' || doc[at+5] != 'u' || !ok || lo < 0xdc00 || lo > 0xdfff {
			return 0, bad("unpaired high surrogate")
		}
		return 10, nil
	}
	return 4, nil
}

func lessUTF16(a, b string) bool {
	x, y := utf16.Encode([]rune(a)), utf16.Encode([]rune(b))
	for i := 0; i < len(x) && i < len(y); i++ {
		if x[i] != y[i] {
			return x[i] < y[i]
		}
	}
	return len(x) < len(y)
}

func writeString(out *bytes.Buffer, s string) {
	out.WriteByte('"')
	for _, r := range s {
		switch {
		case r == '"' || r == '\\':
			out.WriteByte('\\')
			out.WriteRune(r)
		case r == '\b':
			out.WriteString(`\b`)
		case r == '\f':
			out.WriteString(`\f`)
		case r == '\n':
			out.WriteString(`\n`)
		case r == '\r':
			out.WriteString(`\r`)
		case r == '\t':
			out.WriteString(`\t`)
		case r < 0x20:
			fmt.Fprintf(out, `\u%04x`, r)
		default:
			out.WriteRune(r)
		}
	}
	out.WriteByte('"')
}
