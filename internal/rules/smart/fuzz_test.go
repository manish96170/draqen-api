package smart

import (
	"testing"

	"github.com/manish96170/draqen-api/internal/platform/clock"
)

var fuzzSeeds = []string{
	``, `plain`, `{{issue.key}}`, `{{ issue.title | upper | truncate:3 }}`, `\{{x}}`, `\\{{x}}`, `{{`, `}}`, `{{}}`,
	`{{a|default:"}}"}}`, `{{issue.labels[0]}}`, `{{issue.assignees[1].name|lower}}`, `{{a[99999]}}`, `{{a|nope}}`,
	`{{issue.due_date|date:"YYYY-MM-DD HH:mm":"Asia/Kolkata"}}`, `{{now|plus_duration:"P1Y2M3DT4H"}}`,
	`{{issue.title|html_escape|slack_escape|markdown_escape|json}}`, `{{trigger.comment.body}}`, `{{issue.nothing|required}}`,
	`{{issue.number|default:1}}`, `{{x|default:"\"}}`, "{{a|default:\"\\n\"}}", "\xff{{a}}", `{{a.b.c.d.e.f.g.h.i.j.k.l.m.n.o.p.q}}`,
	`{{issue.labels|join:","|size|default:true}}`, `{{ . }}`, `{{{a}}}`, `{{a|default:-1.5}}`, `{{issue.description_text}}`,
	`<img alt={{issue.key}}>`, `<a href="{{issue.key|urlencode}}" onclick='{{a}}'>`, `<script>{{a}}</script>`, `<!-- {{a}} -->`, `<p>{{issue.title}}</p>`,
}

var allSinks = []Sink{SinkText, SinkSlack, SinkHTML, SinkJSON, SinkMarkdown}

// FuzzParseEval: nothing panics, an accepted template evaluates deterministically within the output bound, and an
// external audience never receives an internal value. The seeds run in every normal `go test`.
func FuzzParseEval(f *testing.F) {
	for _, s := range fuzzSeeds {
		f.Add(s)
	}
	f.Fuzz(func(t *testing.T, src string) {
		tpl, err := Parse(src)
		if err != nil {
			return
		}
		checkAcceptedImpliesStrict(t, tpl, src)
		for _, sink := range allSinks {
			a, errA := tpl.Eval(fuzzEnv(false), sink)
			b, errB := tpl.Eval(fuzzEnv(false), sink)
			if codeOf(errA) != codeOf(errB) || a.Text != b.Text || a.Taint != b.Taint {
				t.Fatalf("not deterministic for %q on %s", src, sink)
			}
			if errA == nil && len(a.Text) > MaxOutputBytes {
				t.Fatalf("output over the bound for %q", src)
			}
			if _, err := tpl.Eval(fuzzEnv(true), sink); err == nil && a.Taint != CustomerSafe {
				t.Fatalf("internal value reached an external sink for %q", src)
			}
		}
	})
}

// FuzzEscape: every escaper yields text without the characters that are special in its sink.
func FuzzEscape(f *testing.F) {
	for _, s := range append(fuzzSeeds, "<script>", "@here", "a\x00b", "\u2028", `"'&<>`) {
		f.Add(s)
	}
	f.Fuzz(func(t *testing.T, s string) {
		if out := Escape(SinkHTML, s); containsAny(out, `<>"'`) {
			t.Fatalf("html: %q", out)
		}
		if out := Escape(SinkSlack, s); containsAny(out, `<>`) {
			t.Fatalf("slack: %q", out)
		}
		if out := Escape(SinkJSON, s); containsAny(out, "<>&\n\r\t") || !validJSONString(out) {
			t.Fatalf("json: %q", out)
		}
		if out := Escape(SinkMarkdown, s); containsUnescaped(out, "<>[]()*_`#") {
			t.Fatalf("markdown: %q", out)
		}
		if out := Escape(SinkText, s); containsAny(out, "\x00\x01\x1b\r") {
			t.Fatalf("text: %q", out)
		}
	})
}

func fuzzEnv(external bool) *Env {
	p := &mapProvider{vals: fixtures()}
	return &Env{Provider: p, Budget: NewBudget(clock.Fake(t0)), External: external}
}
