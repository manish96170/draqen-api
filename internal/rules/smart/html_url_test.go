package smart

import "testing"

const u = `{{issue.title|urlencode}}`

func TestURLAttributePrefixes(t *testing.T) {
	runPlacements(t, []placement{
		{"whole value", `<a href="` + u + `">`, true},
		{"absolute path", `<a href="/p/` + u + `">`, true},
		{"fragment", `<a href="#` + u + `">`, true},
		{"query", `<a href="?q=` + u + `">`, true},
		{"dot slash", `<a href="./x/` + u + `">`, true},
		{"dot dot slash", `<a href="../x/` + u + `">`, true},
		{"https static host", `<a href="https://x.example/p/` + u + `">`, true},
		{"HTTP uppercase static host", `<a href="HTTP://x.example/?q=` + u + `">`, true},
		{"mailto", `<a href="mailto:a@x.example?subject=` + u + `">`, true},
		{"tel", `<a href="tel:` + u + `">`, true},
		{"leading space then expression", `<a href="  ` + u + `">`, true},
		{"second expression after first", `<a href="` + u + `/` + u + `">`, true},
		{"query with ampersand entity", `<a href="/p?a=1&amp;b=` + u + `">`, true},
		{"entity-encoded slash is a path", `<a href="&#47;p/` + u + `">`, true},
		{"javascript prefix", `<a href="javascript:` + u + `">`, false},
		{"javascript uppercase", `<a href="JavaScript:` + u + `">`, false},
		{"javascript tab", "<a href=\"java\tscript:" + u + `">`, false},
		{"javascript newline", "<a href=\"java\nscript:" + u + `">`, false},
		{"javascript leading control", "<a href=\"\x01javascript:" + u + `">`, false},
		{"javascript leading space", `<a href="   javascript:` + u + `">`, false},
		{"javascript decimal entity", `<a href="&#106;avascript:` + u + `">`, false},
		{"javascript hex entity", `<a href="&#x6a;avascript:` + u + `">`, false},
		{"javascript entity without semicolon", `<a href="&#106avascript:` + u + `">`, false},
		{"javascript colon entity", `<a href="javascript&colon;` + u + `">`, false},
		{"javascript tab entity", `<a href="java&Tab;script:` + u + `">`, false},
		{"javascript newline entity", `<a href="java&NewLine;script:` + u + `">`, false},
		{"data prefix", `<a href="data:text/html,` + u + `">`, false},
		{"vbscript prefix", `<a href="vbscript:` + u + `">`, false},
		{"unknown scheme", `<a href="ftp://x.example/` + u + `">`, false},
		{"http with dynamic host", `<a href="https://` + u + `">`, false},
		{"http without slashes", `<a href="https:` + u + `">`, false},
		{"bare word prefix", `<a href="page/` + u + `">`, false},
		{"src javascript", `<img src="javascript:` + u + `">`, false},
		{"form action data", `<form action="data:,` + u + `">`, false},
		{"formaction vbscript", `<button formaction='vbscript:` + u + `'>`, false},
		{"xlink href", `<use xlink:href="javascript:` + u + `">`, false},
		{"no urlencode at start", `<a href="` + x + `">`, false},
		{"meta content without safe prefix", `<meta http-equiv="refresh" content="0;url=` + u + `">`, false},
	})
}

func TestURLSchemeRuntimeAllowList(t *testing.T) {
	for v, want := range map[string]bool{
		"": true, "/a": true, "a/b?c:d": true, "#x": true, "page.html": true, "https://x.example": true,
		"HTTP://x.example": true, "mailto:a@x.example": true, "tel:+100": true,
		"javascript:alert(1)": false, "JAVASCRIPT:1": false, " \tjavascript:1": false, "java\tscript:1": false,
		"java\nscript:1": false, "\x00\x01javascript:1": false, "data:text/html,x": false, "vbscript:x": false, "ftp://a": false,
	} {
		if got := urlSchemeOK(v); got != want {
			t.Fatalf("urlSchemeOK(%q) = %v, want %v", v, got, want)
		}
	}
}

func TestURLStartIsChecked(t *testing.T) {
	tpl := mustParse(t, `<a href="`+u+`">`)
	if errs := tpl.CheckHTMLContext(); len(errs) != 0 || !tpl.Parts[1].Expr.urlStart {
		t.Fatalf("the start expression must be marked for the runtime check: %v", errs)
	}
	env, _, p := newEnv(t)
	p.vals["issue.title"] = Str("javascript:alert(1)")
	res, err := tpl.Eval(env, SinkHTML)
	if err != nil || res.Text != `<a href="javascript%3Aalert%281%29">` {
		t.Fatalf("urlencode neutralises the colon: %q %v", res.Text, err)
	}
	tpl2 := mustParse(t, `<a href="/x/`+u+`">`)
	_, _ = tpl2.Eval(env, SinkHTML)
	if tpl2.Parts[1].Expr.urlStart {
		t.Fatal("an expression after a safe prefix is not a URL start")
	}
}
