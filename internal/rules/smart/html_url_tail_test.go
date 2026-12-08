package smart

import "testing"

func TestURLAttributeLiteralTail(t *testing.T) {
	runPlacements(t, []placement{
		{"colon tail (reviewer 1)", `<a href="` + u + `:alert(1)">`, false},
		{"colon entity tail (reviewer 2)", `<a href="` + u + `&colon;alert(1)">`, false},
		{"numeric entity tail (reviewer 3)", `<a href="` + u + `&#58;alert(1)">`, false},
		{"two expressions then colon (reviewer 4)", `<a href="{{issue.key|urlencode}}` + u + `:alert(1)">`, false},
		{"hex entity tail", `<a href="` + u + `&#x3a;alert(1)">`, false},
		{"upper hex entity tail", `<a href="` + u + `&#X3A;alert(1)">`, false},
		{"tab then colon", "<a href=\"" + u + "\t:alert(1)\">", false},
		{"newline then colon", "<a href=\"" + u + "\n:alert(1)\">", false},
		{"plain word tail", `<a href="` + u + `page">`, false},
		{"space tail", `<a href="` + u + ` /x">`, false},
		{"dot tail", `<a href="` + u + `.html">`, false},
		{"dash tail", `<a href="` + u + `-x">`, false},
		{"expression then expression", `<a href="` + u + u + `">`, false},
		{"expression expression slash", `<a href="` + u + u + `/x">`, false},
		{"single quoted colon tail", `<a href='` + u + `:x'>`, false},
		{"src colon tail", `<img src="` + u + `:x">`, false},
		{"action colon tail", `<form action="` + u + `:x">`, false},
		{"template ends inside the value", `<a href="` + u, false},
		{"other quote char in tail", `<a href="` + u + `'x">`, false},
		{"whitespace prefix then colon tail", `<a href="  ` + u + `:x">`, false},
		{"value is only the expression", `<a href="` + u + `">`, true},
		{"slash tail", `<a href="` + u + `/x">`, true},
		{"query tail", `<a href="` + u + `?q=1">`, true},
		{"fragment tail", `<a href="` + u + `#top">`, true},
		{"expression slash expression", `<a href="` + u + `/` + u + `">`, true},
		{"slash tail with colon later", `<a href="` + u + `/a:b">`, true},
		{"single quoted slash tail", `<a href='` + u + `/x'>`, true},
		{"safe prefix path", `<a href="/x/` + u + `">`, true},
		{"safe prefix https", `<a href="https://example.com/` + u + `?q=1">`, true},
		{"safe prefix fragment", `<a href="#` + u + `">`, true},
		{"safe prefix query then colon tail", `<a href="?a=` + u + `:b">`, true},
		{"safe prefix two expressions colon", `<a href="/p/` + u + u + `:b">`, true},
		{"mailto prefix colon tail", `<a href="mailto:` + u + `:x">`, true},
		{"non URL attribute colon tail", `<a title="` + u + `:alert(1)">`, true},
		{"text colon tail", u + `:alert(1)`, true},
	})
}

// With the static rule removed, the rendered value of every URL attribute is still checked by Eval.
func TestFinalValueCheckCatchesWhatTheStaticRuleWouldMiss(t *testing.T) {
	for _, src := range []string{
		`<a href="` + u + `:alert(1)">`, `<a href="` + u + `&colon;alert(1)">`, `<a href="` + u + `&#58;alert(1)">`,
		`<a href="{{issue.key|urlencode}}` + u + `:alert(1)">`, `<a href="` + u + "\t" + `:alert(1)">`,
	} {
		tpl := mustParse(t, src)
		if len(tpl.CheckHTMLContext()) == 0 {
			t.Fatalf("the static rule must refuse %q", src)
		}
		tpl.htmlErrs = nil // simulate the static rule being gone
		env, _, p := newEnv(t)
		p.vals["issue.title"], p.vals["issue.key"] = Str("javascript"), Str("")
		if _, err := tpl.Eval(env, SinkHTML); codeOf(err) != CodeURLScheme {
			t.Fatalf("%q: the final value check must refuse it: %v", src, err)
		}
	}
}

func TestFinalValueCheckAllowsGoodValues(t *testing.T) {
	cases := map[string]string{
		`<a href="` + u + `">`:                      `<a href="https%3A%2F%2Fx.example">`,
		`<a href="/x/` + u + `" title="` + x + `">`: `<a href="/x/https%3A%2F%2Fx.example" title="https://x.example">`,
		`<a href="mailto:` + u + `">`:               `<a href="mailto:https%3A%2F%2Fx.example">`,
	}
	for src, want := range cases {
		env, _, p := newEnv(t)
		p.vals["issue.title"] = Str("https://x.example")
		res, err := mustParse(t, src).Eval(env, SinkHTML)
		if err != nil || res.Text != want {
			t.Fatalf("%q: %q %v", src, res.Text, err)
		}
	}
}

func TestFinalValueSchemeAllowList(t *testing.T) {
	for v, want := range map[string]bool{
		"": true, "/a": true, "a/b?c:d": true, "#x": true, "page.html": true, "https://x.example": true, "HTTP://x": true,
		"mailto:a@x.example": true, "tel:+100": true, "javascript:1": false, "JAVASCRIPT:1": false, " \tjavascript:1": false,
		"java\tscript:1": false, "\x01javascript:1": false, "data:text/html,x": false, "vbscript:x": false, "ftp://a": false,
	} {
		if got := urlSchemeOK(v); got != want {
			t.Fatalf("urlSchemeOK(%q) = %v, want %v", v, got, want)
		}
	}
}

func TestFinalValueCheckFailsClosedOnStructureMismatch(t *testing.T) {
	tpl := mustParse(t, `<a href="`+u+`">`)
	tpl.CheckHTMLContext()
	tpl.htmlURLCount++
	env, _, _ := newEnv(t)
	if _, err := tpl.Eval(env, SinkHTML); codeOf(err) != CodeURLScheme {
		t.Fatalf("a changed URL structure must fail closed: %v", err)
	}
}
