package smart

import (
	"encoding/json"
	"strings"
	"testing"
)

func TestEscapePerSink(t *testing.T) {
	cases := []struct {
		name string
		sink Sink
		in   string
		want string
	}{
		{"text keeps markup", SinkText, `<b>&"x"</b>`, `<b>&"x"</b>`},
		{"text drops controls", SinkText, "a\x00b\rc\x1bd\te\nf", "abc" + "d\te\nf"},
		{"text repairs UTF-8", SinkText, "a\xffb", "a\uFFFDb"},
		{"html markup", SinkHTML, `<script>alert("x")</script>`, `&lt;script&gt;alert(&#34;x&#34;)&lt;/script&gt;`},
		{"html ampersand and quote", SinkHTML, `a&b'c`, `a&amp;b&#39;c`},
		{"html attribute breakout", SinkHTML, `" onmouseover="x`, `&#34; onmouseover=&#34;x`},
		{"slack control characters", SinkSlack, `<https://x.example|click> & <!here>`, `&lt;https://x.example|click&gt; &amp; &lt;!here&gt;`},
		{"slack user mention token", SinkSlack, `<@U123>`, `&lt;@U123&gt;`},
		{"slack broadcast word", SinkSlack, `@here @Channel @EVERYONE`, "@\u200bhere @\u200bChannel @\u200bEVERYONE"},
		{"slack plain at sign", SinkSlack, `mail a@b.example`, `mail a@b.example`},
		{"json quote and backslash", SinkJSON, `a"b\c`, `a\"b\\c`},
		{"json newline and control", SinkJSON, "a\nb\x01", `a\nb\u0001`},
		{"json angle brackets", SinkJSON, `</script>&`, `\u003c/script\u003e\u0026`},
		{"json line separators", SinkJSON, "a\u2028b", `a\u2028b`},
		{"markdown emphasis and link", SinkMarkdown, `*b* [x](http://e.example)`, `\*b\* \[x\]\(http\://e\.example\)`},
		{"markdown heading and list", SinkMarkdown, "# h\n- i\n1. n", "\\# h\n\\- i\n1\\. n"},
		{"markdown html and mention", SinkMarkdown, `<img src=x> @ana`, `\<img src\=x\> \@ana`},
		{"markdown backslash first", SinkMarkdown, `\*`, `\\\*`},
	}
	for _, c := range cases {
		t.Run(c.name, func(t *testing.T) {
			if got := Escape(c.sink, c.in); got != c.want {
				t.Fatalf("Escape(%s, %q) = %q, want %q", c.sink, c.in, got, c.want)
			}
		})
	}
}

func TestEscapeJSONRoundTrips(t *testing.T) {
	for _, in := range []string{"plain", "q\"uote", "nl\n", "\x00\x1f", "é✓😀", "<>&", "\u2028\u2029"} {
		var out string
		if err := json.Unmarshal([]byte(`"`+Escape(SinkJSON, in)+`"`), &out); err != nil || out != in {
			t.Fatalf("%q does not round trip: %q %v", in, out, err)
		}
	}
}

func TestEvalEscapesValuesPerSink(t *testing.T) {
	const title = `Fix <b>login</b> & more`
	runEvalCases(t, []evalCase{
		{"html", `{{issue.title}}`, SinkHTML, `Fix &lt;b&gt;login&lt;/b&gt; &amp; more`},
		{"slack", `{{issue.title}}`, SinkSlack, `Fix &lt;b&gt;login&lt;/b&gt; &amp; more`},
		{"json", `{{issue.title}}`, SinkJSON, `Fix \u003cb\u003elogin\u003c/b\u003e \u0026 more`},
		{"markdown", `{{issue.title}}`, SinkMarkdown, `Fix \<b\>login\</b\> \& more`},
		{"text", `{{issue.title}}`, SinkText, title},
		{"template text is trusted", `<b>{{issue.key}}</b>`, SinkHTML, `<b>DQ-12</b>`},
		{"list elements escaped one by one", `{{issue.labels}}`, SinkHTML, `bug, ui`},
		{"explicit escape equals sink escape", `{{issue.title|html_escape}}`, SinkHTML, `Fix &lt;b&gt;login&lt;/b&gt; &amp; more`},
		{"escape twice is once", `{{issue.title|html_escape|html_escape}}`, SinkHTML, `Fix &lt;b&gt;login&lt;/b&gt; &amp; more`},
		{"other-sink escape is escaped again", `{{issue.title|slack_escape}}`, SinkHTML, `Fix &amp;lt;b&amp;gt;login&amp;lt;/b&amp;gt; &amp;amp; more`},
		{"filter after escape re-escapes", `{{issue.title|html_escape|upper}}`, SinkHTML, `FIX &amp;LT;B&amp;GT;LOGIN&amp;LT;/B&amp;GT; &amp;AMP; MORE`},
		{"numbers are not escaped", `{{issue.estimate}}`, SinkMarkdown, `1.5`},
	})
}

func TestNoRawSpecialsReachSink(t *testing.T) {
	bad := map[Sink]string{SinkHTML: `<>"'`, SinkSlack: `<>`, SinkJSON: "<>&\n", SinkMarkdown: ""}
	payload := "<b>\"x\"</b> & 'y' <!here> \n *z*"
	for sink, chars := range bad {
		env, _, p := newEnv(t)
		p.vals["issue.evil"] = Str(payload)
		res, err := mustParse(t, `{{issue.evil}}`).Eval(env, sink)
		if err != nil || strings.ContainsAny(res.Text, chars) || sink == SinkJSON && !json.Valid([]byte(`"`+res.Text+`"`)) {
			t.Fatalf("%s: %q (%v)", sink, res.Text, err)
		}
	}
}
