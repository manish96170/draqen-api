package smart

import (
	"math/rand"
	"strings"
	"testing"
)

// strictSafe is an independent, deliberately stricter model: every expression must sit in text or in the quoted
// value of an ordinary attribute, in a template without any of the openers the real checker refuses.
func strictSafe(t *Template) bool {
	exprs, risky := 0, false
	for _, p := range t.Parts {
		if p.Expr != nil {
			exprs++
		} else if strictRisky(strings.ToLower(p.Text)) {
			risky = true
		}
	}
	if exprs == 0 {
		return true
	}
	if risky {
		return false
	}
	m := &strictMachine{mode: 't'}
	for _, p := range t.Parts {
		if p.Expr == nil {
			m.feed(p.Text)
		} else if !m.placed(p.Expr) {
			return false
		}
	}
	return true
}

func strictRisky(s string) bool {
	banned := []string{"!", "?", "script", "style", "svg", "math", "noscript", "template", "iframe", "object", "embed",
		"applet", "frame", "noembed", "noframes", "xmp", "plaintext", "base", "meta", "link"}
	for i := 0; i < len(s); i++ {
		if s[i] != '<' {
			continue
		}
		rest := strings.TrimPrefix(s[i+1:], "/")
		for _, b := range banned {
			if strings.HasPrefix(rest, b) {
				return true
			}
		}
	}
	return false
}

func checkAcceptedImpliesStrict(t *testing.T, tpl *Template, src string) {
	t.Helper()
	if len(tpl.CheckHTMLContext()) == 0 && !strictSafe(tpl) {
		t.Fatalf("accepted by CheckHTMLContext but unsafe in the strict model: %q", src)
	}
}

func TestAcceptedMeansPlacementSafe(t *testing.T) {
	frags := []string{"a ", "<p>", "</p>", "<b ", "<a href=\"", "<a href='/", "<a href=\"/x/", "<img alt=\"", "<img alt=", "<div class='", "\"", "'",
		">", "=", " ", "<", "<script>", "</script>", "<svg>", "<math>", "<!--", "-->", "<noscript>", "<style>", "<template>", "<a onclick=\"",
		"<p style=\"", "<iframe srcdoc=\"", "<a title=\"", "&#106;avascript:", "javascript:", "https://h.example/", "mailto:", "{{issue.key}}",
		"{{issue.key|urlencode}}", "{{issue.key|upper}}", "<x-y>", "<!", "<?", "<SCRIPT\t", "</", "<form action=\"", "<textarea>", "<title>"}
	r := rand.New(rand.NewSource(11))
	accepted, rejected := 0, 0
	for i := 0; i < 40000; i++ {
		var sb strings.Builder
		for n := r.Intn(9) + 1; n > 0; n-- {
			sb.WriteString(frags[r.Intn(len(frags))])
		}
		tpl, err := Parse(sb.String())
		if err != nil {
			continue
		}
		if len(tpl.CheckHTMLContext()) == 0 {
			accepted++
		} else {
			rejected++
		}
		checkAcceptedImpliesStrict(t, tpl, sb.String())
	}
	if accepted < 2000 || rejected < 2000 {
		t.Fatalf("the generator must reach both sides: accepted %d rejected %d", accepted, rejected)
	}
}

func TestStrictModelCatchesTheRoundThreeReproducers(t *testing.T) {
	for _, src := range []string{
		`<script><!--<script></script>` + x + `</script>`, `<svg><style><a href="</style>` + x + `">k</a></svg>`,
		`<noscript><a href="</noscript>` + x + `">k</a></noscript>`, `<img alt=` + x + `>`, `<a href="javascript:` + u + `">`,
	} {
		if strictSafe(mustParse(t, src)) {
			t.Fatalf("the strict model must refuse %q", src)
		}
	}
}
