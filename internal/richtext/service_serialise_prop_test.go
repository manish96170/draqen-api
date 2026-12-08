package richtext

import (
	"math/rand"
	"regexp"
	"strings"
	"testing"
)

// hasRawLT reports a "<" that is not backslash-escaped.
func hasRawLT(md string) bool {
	for i := 0; i < len(md); i++ {
		switch md[i] {
		case '\\':
			i++
		case '<':
			return true
		}
	}
	return false
}

var (
	tagRe  = regexp.MustCompile(`<(/?)([a-z0-9]+)((?: [a-z]+="[^"<>]*")*)>`)
	hrefRe = regexp.MustCompile(` (href|src)="([^"]*)"`)
	allow  = set("p", "h1", "h2", "h3", "ul", "ol", "li", "blockquote", "pre", "code", "hr", "br", "table", "tbody", "tr", "td", "th",
		"strong", "em", "s", "a", "img", "span")
)

// checkHTML asserts the invariants of ToEmailHTML: every "<" starts one of the fixed tags, attributes are quoted and
// escaped, URLs pass the allow-list, links are hardened.
func checkHTML(t testing.TB, h string) {
	t.Helper()
	rest := h
	for {
		i := strings.IndexByte(rest, '<')
		if i < 0 {
			break
		}
		m := tagRe.FindStringSubmatchIndex(rest[i:])
		if m == nil || m[0] != 0 {
			t.Fatalf("unexpected markup at %q", rest[i:min(i+60, len(rest))])
		}
		tag := rest[i+m[4] : i+m[5]]
		if !allow[tag] {
			t.Fatalf("tag %q not allowed", tag)
		}
		attrs := rest[i+m[6] : i+m[7]]
		if tag == "a" && m[3] == m[2] && !strings.Contains(attrs, linkRel) {
			t.Fatalf("link without rel and target hardening: %q", attrs)
		}
		for _, a := range hrefRe.FindAllStringSubmatch(attrs, -1) {
			u := strings.NewReplacer("&amp;", "&", "&#34;", `"`, "&#39;", "'").Replace(a[2])
			if _, ok := safeURL(u, linkSchemes); !ok {
				t.Fatalf("attribute %s=%q not allowed", a[1], a[2])
			}
			if a[1] == "src" && !strings.HasPrefix(u, "http") && !strings.HasPrefix(u, "/") {
				t.Fatalf("image src %q", u)
			}
		}
		rest = rest[i+m[1]:]
	}
}

var words = []string{"a", "<script>alert(1)</script>", "&amp;", "*x*", "_y_", "`z`", "# h", "1. n", "- m", "|p|", `\`, "[l](m)", "![i](j)", "<b>", "é", "مرحبا", "😀", "javascript:alert(1)", "\n", " ", "```", `"`, "'", ">", "~~", "==", "\n\n", "\n  \n", "x\n:---", "-\n:-", "http://a.b", "www.a.b", "a@b.co", "  \n", "~", "***"}

func randText(r *rand.Rand) string {
	var b strings.Builder
	for i := r.Intn(5) + 1; i > 0; i-- {
		b.WriteString(words[r.Intn(len(words))])
	}
	return b.String()
}

func jtxt(s string, marks ...string) map[string]any {
	n := map[string]any{"type": "text", "text": s}
	var ms []any
	for _, m := range marks {
		if strings.Contains(m, ":") {
			ms = append(ms, map[string]any{"type": "link", "attrs": map[string]any{"href": m}})
		} else {
			ms = append(ms, map[string]any{"type": m})
		}
	}
	if ms != nil {
		n["marks"] = ms
	}
	return n
}

func randInline(r *rand.Rand, noCode bool) []any {
	var out []any
	for i := r.Intn(4) + 1; i > 0; i-- {
		var marks []string
		for _, m := range []string{"bold", "italic", "strike", "code"} {
			if r.Intn(4) == 0 && (!noCode || m != "code") {
				marks = append(marks, m)
			}
		}
		if r.Intn(4) == 0 {
			marks = append(marks, []string{"https://e.com/a_(b)?q=\"1\"&r=<2>", "mailto:a@e.com", "http://x.org/"}[r.Intn(3)])
		}
		out = append(out, jtxt(randText(r), marks...))
		switch r.Intn(8) {
		case 0:
			out = append(out, map[string]any{"type": "hardBreak"})
		case 1:
			out = append(out, map[string]any{"type": "mention", "attrs": map[string]any{"user_id": u1}})
		case 2:
			out = append(out, map[string]any{"type": "emoji", "attrs": map[string]any{"shortcode": "a_b"}})
		}
	}
	return out
}
