package smart

import "testing"

const x = `{{issue.title}}`

type placement struct {
	name, tpl string
	ok        bool
}

func TestHTMLPlacementsSupported(t *testing.T) {
	runPlacements(t, []placement{
		{"text", `<p>` + x + `</p>`, true},
		{"text only", x, true},
		{"text after tags", `<div><b>a</b> ` + x + `</div>`, true},
		{"double quoted attribute", `<img alt="` + x + `">`, true},
		{"single quoted attribute", `<img alt='` + x + `'>`, true},
		{"quoted with prefix", `<a title="Issue: ` + x + `!">t</a>`, true},
		{"quoted after other attributes", `<a class=b id="i" title="` + x + `">`, true},
		{"unquoted attribute earlier, quoted here", `<a class=b title="` + x + `">`, true},
		{"data attribute", `<div data-title="` + x + `">`, true},
		{"aria attribute", `<div aria-label='` + x + `'>`, true},
		{"value attribute", `<input value="` + x + `">`, true},
		{"uppercase tag and attribute", `<IMG ALT="` + x + `">`, true},
		{"newline inside tag", "<img\n alt=\"" + x + `">`, true},
		{"text in title", `<title>` + x + `</title>`, true},
		{"text in textarea", `<textarea>` + x + `</textarea>`, true},
		{"after a closed comment", `<!-- c -->` + x, true},
		{"after closed script", `<script>var a;</script>` + x, true},
		{"after closed style", `<style>a{}</style><p>` + x, true},
		{"after closed script uppercase", `<SCRIPT>a</SCRIPT>` + x, true},
		{"less-than in text is text", `a < b ` + x, true},
		{"href with urlencode last", `<a href="/p?q={{issue.title|urlencode}}">`, true},
		{"src single quoted urlencode", `<img src='{{issue.title|urlencode}}'>`, true},
		{"href default then urlencode", `<a href="{{issue.title|default:"x"|urlencode}}">`, true},
		{"self closing tag then text", `<br/>` + x, true},
		{"two expressions in text", x + `<i>` + x + `</i>`, true},
		{"no HTML at all", `plain {{issue.key}}`, true},
	})
}

func TestHTMLPlacementsRejected(t *testing.T) {
	runPlacements(t, []placement{
		{"unquoted attribute", `<img alt=` + x + `>`, false},
		{"unquoted after space", `<img alt= ` + x + `>`, false},
		{"unquoted continues", `<img alt=a` + x + `>`, false},
		{"tag name", `<` + x + `>`, false},
		{"tag name continues", `<a` + x + ` href="/">`, false},
		{"closing tag name", `</` + x + `>`, false},
		{"attribute name", `<a ` + x + `="v">`, false},
		{"attribute name continues", `<a hr` + x + `="v">`, false},
		{"between attributes", `<a b="1" ` + x + `>`, false},
		{"after attribute name", `<a b ` + x + `>`, false},
		{"comment", `<!-- ` + x + ` -->`, false},
		{"comment after text", `a<!--` + x, false},
		{"bogus comment", `<!` + x + `>`, false},
		{"script content", `<script>var a="` + x + `";</script>`, false},
		{"script with attributes", `<script type="x">` + x + `</script>`, false},
		{"script self closing syntax", `<script/>` + x, false},
		{"style content", `<style>a{color:` + x + `}</style>`, false},
		{"iframe content", `<iframe>` + x + `</iframe>`, false},
		{"noscript content", `<noscript>` + x + `</noscript>`, false},
		{"xmp content", `<xmp>` + x + `</xmp>`, false},
		{"event handler", `<a onclick="` + x + `">`, false},
		{"event handler uppercase", `<a ONLOAD="` + x + `">`, false},
		{"event handler single quoted", `<a onerror='` + x + `'>`, false},
		{"event handler with urlencode", `<a onclick="{{issue.title|urlencode}}">`, false},
		{"href without filter", `<a href="` + x + `">`, false},
		{"href with prefix without filter", `<a href="/p/` + x + `">`, false},
		{"href urlencode not last", `<a href="{{issue.title|urlencode|upper}}">`, false},
		{"href other filter", `<a href="{{issue.title|trim}}">`, false},
		{"src", `<img src="` + x + `">`, false},
		{"action", `<form action="` + x + `">`, false},
		{"formaction", `<button formaction='` + x + `'>`, false},
		{"srcset", `<img srcset="` + x + `">`, false},
		{"poster", `<video poster="` + x + `">`, false},
		{"style attribute", `<p style="` + x + `">`, false},
		{"style attribute with urlencode", `<p style="{{issue.title|urlencode}}">`, false},
		{"srcdoc", `<iframe srcdoc="` + x + `">`, false},
		{"meta refresh content", `<meta http-equiv="refresh" content="0;url=` + x + `">`, false},
		{"inside open script after attribute value", `<script src="a">` + x, false},
		{"open script never closed", `<script>` + x + `<p>` + x, false},
		{"plaintext", `<plaintext>` + x, false},
	})
}

func runPlacements(t *testing.T, cases []placement) {
	t.Helper()
	for _, c := range cases {
		t.Run(c.name, func(t *testing.T) {
			tpl := mustParse(t, c.tpl)
			errs := tpl.CheckHTMLContext()
			if c.ok && len(errs) != 0 || !c.ok && (len(errs) == 0 || errs[0].Code != CodeHTMLContext) {
				t.Fatalf("%q: errors %v, want ok=%v", c.tpl, errs, c.ok)
			}
			env, _, _ := newEnv(t)
			_, err := tpl.Eval(env, SinkHTML)
			if !c.ok && codeOf(err) != CodeHTMLContext || c.ok && err != nil {
				t.Fatalf("eval %q: %v", c.tpl, err)
			}
		})
	}
}

func TestOtherSinksIgnoreHTMLPlacement(t *testing.T) {
	for _, sink := range []Sink{SinkText, SinkSlack, SinkJSON, SinkMarkdown} {
		if res, err := evalText(t, `<img alt=`+x+`>`, sink); err != nil || res.Text == "" {
			t.Fatalf("%s: %v", sink, err)
		}
	}
}

func TestUnquotedAttributeCannotBreakOut(t *testing.T) {
	env, _, p := newEnv(t)
	p.vals["issue.title"] = Str(`x onerror=alert(1)`)
	if _, err := mustParse(t, `<img alt={{issue.title}}>`).Eval(env, SinkHTML); codeOf(err) != CodeHTMLContext {
		t.Fatalf("the reported breakout must be refused: %v", err)
	}
	res, err := mustParse(t, `<img alt="{{issue.title}}">`).Eval(env, SinkHTML)
	if err != nil || res.Text != `<img alt="x onerror=alert(1)">` {
		t.Fatalf("quoted is fine and stays inside the quotes: %q %v", res.Text, err)
	}
}

func TestHTMLEscapeAttributeValueExtras(t *testing.T) {
	if got := Escape(SinkHTML, "a`b\nc\td"); got != "a&#96;b&#10;c&#9;d" {
		t.Fatalf("got %q", got)
	}
}

func TestPlacementErrorsAreOnePerExpression(t *testing.T) {
	errs := mustParse(t, `<a href=`+x+`>`+x+`<b onclick="`+x+`">`).CheckHTMLContext()
	if len(errs) != 2 || errs[0].Pos >= errs[1].Pos {
		t.Fatalf("got %v", errs)
	}
	if mustParse(t, `<p>`+x).SinkErrors(SinkText) != nil {
		t.Fatal("only html has placement rules")
	}
}
