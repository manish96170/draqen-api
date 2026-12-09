package translation

import (
	"strings"

	"github.com/manish96170/draqen-api/internal/translation/segment"
)

// convertMode rewrites a restored text (p and r tokens still in it) from the token syntax and escaping of one markup mode to another.
// A provider of another mode served the segment or its cache entry; the document is rebuilt in one mode. Invalid tokens are kept as
// they are, so segment.Rebuild still rejects the text.
func convertMode(s string, from, to segment.Mode) string {
	if from == to {
		return s
	}
	toks, err := segment.Scan(s)
	if err != nil {
		return s
	}
	var sb strings.Builder
	var open []int // run numbers, for the closing marker of XML mode, which has no number
	pos := 0
	for _, t := range toks {
		sb.WriteString(retext(s[pos:t.Start], from, to))
		pos = t.End
		raw := s[t.Start:t.End]
		switch {
		case !t.Valid:
			sb.WriteString(raw)
		case t.Role == segment.Close:
			sb.WriteString(closeToken(raw, t, to, &open))
		default:
			if t.Role == segment.Open {
				open = append(open, t.N)
			}
			sb.WriteString(openToken(raw, t, to))
		}
	}
	sb.WriteString(retext(s[pos:], from, to))
	return sb.String()
}

func retext(s string, from, to segment.Mode) string {
	return segment.EscapeText(to, segment.UnescapeText(from, s))
}

func openToken(raw string, t segment.Token, to segment.Mode) string {
	if out, err := segment.Render(to, t.Kind, t.N); err == nil {
		return out
	}
	return raw
}

func closeToken(raw string, t segment.Token, to segment.Mode, open *[]int) string {
	n := t.N
	if n < 0 {
		if len(*open) == 0 {
			return raw
		}
		n = (*open)[len(*open)-1]
	}
	if k := len(*open); k > 0 {
		*open = (*open)[:k-1]
	}
	return segment.RenderClose(to, n)
}
