package smart

import (
	"math/rand"
	"os"
	"strconv"
	"strings"
	"testing"
	"time"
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
	return m.finish()
}

func strictRisky(s string) bool {
	banned := map[string]bool{"script": true, "style": true, "svg": true, "math": true, "noscript": true, "template": true,
		"iframe": true, "object": true, "embed": true, "applet": true, "frame": true, "frameset": true, "noembed": true,
		"noframes": true, "xmp": true, "plaintext": true, "base": true, "meta": true, "link": true}
	for i := 0; i < len(s); i++ {
		if s[i] != '<' {
			continue
		}
		rest := strings.TrimPrefix(s[i+1:], "/")
		if strings.HasPrefix(rest, "!") || strings.HasPrefix(rest, "?") {
			return true
		}
		if banned[rest[:strings.IndexAny(rest+">", " \t\n\r\f/>")]] {
			return true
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
		"{{issue.key|urlencode}}", "{{issue.key|upper}}", "<x-y>", "<!", "<?", "<SCRIPT\t", "</", "<form action=\"", "<textarea>", "<title>",
		":alert(1)", "&colon;", "&#58;", "&#x3a;", "\t", "\n", "/x", "?q=1", "#f", "{{issue.key|urlencode}}", "{{issue.key|urlencode}}", "<img src=\"", "<a href=\"{{issue.key|urlencode}}", "\">", "\">"}
	seed, stop := int64(11), time.Time{}
	if secs, _ := strconv.Atoi(os.Getenv("SMART_INVARIANT_SECONDS")); secs > 0 { // soak: SMART_INVARIANT_SECONDS=60
		stop = time.Now().Add(time.Duration(secs) * time.Second)
		seed = time.Now().UnixNano()
	}
	r := rand.New(rand.NewSource(seed))
	accepted, rejected := 0, 0
	for i := 0; i < 40000 || time.Now().Before(stop); i++ {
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
		`<a href="` + u + `:alert(1)">`, `<a href="` + u + `&colon;alert(1)">`, `<a href="` + u + `&#58;alert(1)">`, `<a href="` + u + u + `:alert(1)">`,
	} {
		if strictSafe(mustParse(t, src)) {
			t.Fatalf("the strict model must refuse %q", src)
		}
	}
}
