package google

import (
	"regexp"
	"strings"
)

var (
	toXRe    = regexp.MustCompile(`<x id="([pg][0-9]{1,9})"/>`)
	toRRe    = regexp.MustCompile(`<r id="(r[0-9]{1,9})">`)
	spanRe   = regexp.MustCompile(`(?i)<span\b[^>]*>|</span\s*>`)
	spanIDRe = regexp.MustCompile(`\bid\s*=\s*["']([pgr][0-9]{1,9})["']`)
)

// toHTML turns the canonical placeholders into spans Google keeps: atoms and glossary terms become empty
// translate="no" spans, runs become plain spans with the run id.
func toHTML(s string) string {
	s = toXRe.ReplaceAllString(s, `<span translate="no" id="$1"></span>`)
	s = toRRe.ReplaceAllString(s, `<span id="$1">`)
	return strings.ReplaceAll(s, "</r>", "</span>")
}

// fromHTML maps the spans back to the canonical forms. A span with another id (one Google added) is kept as it is,
// so the engine's validation sees the difference rather than the adapter hiding it.
func fromHTML(s string) string {
	var out strings.Builder
	var stack []string
	last := 0
	for _, m := range spanRe.FindAllStringIndex(s, -1) {
		out.WriteString(s[last:m[0]])
		last = m[1]
		tag := s[m[0]:m[1]]
		if tag[1] == '/' {
			out.WriteString(closeSpan(tag, &stack))
			continue
		}
		id := spanIDRe.FindStringSubmatch(tag)
		switch {
		case id == nil:
			stack = append(stack, "")
			out.WriteString(tag)
		case id[1][0] == 'r':
			stack = append(stack, "r")
			out.WriteString(`<r id="` + id[1] + `">`)
		default:
			stack = append(stack, "x")
			out.WriteString(`<x id="` + id[1] + `"/>`)
		}
	}
	out.WriteString(s[last:])
	return out.String()
}

func closeSpan(tag string, stack *[]string) string {
	if len(*stack) == 0 {
		return tag
	}
	top := (*stack)[len(*stack)-1]
	*stack = (*stack)[:len(*stack)-1]
	switch top {
	case "r":
		return "</r>"
	case "x":
		return ""
	}
	return tag
}
