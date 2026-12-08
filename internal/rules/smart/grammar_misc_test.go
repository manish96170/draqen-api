package smart

import "testing"

func TestEvalWarningsAndErrors(t *testing.T) {
	res, err := evalText(t, `{{issue.nothing}}`, SinkText)
	if err != nil || res.Text != "" || len(res.Warnings) != 1 || res.Warnings[0].Code != WarnMissing || res.Warnings[0].Path != "issue.nothing" {
		t.Fatalf("missing must warn: %+v %v", res, err)
	}
	res, _ = evalText(t, `{{issue.assignees[0]}}`, SinkText)
	if len(res.Warnings) != 1 || res.Warnings[0].Code != WarnType {
		t.Fatalf("an object must warn: %+v", res.Warnings)
	}
	res, _ = evalText(t, `{{issue.key|date:"YYYY"}}`, SinkText)
	if len(res.Warnings) < 1 || res.Warnings[0].Code != WarnType {
		t.Fatalf("a bad date input must warn: %+v", res.Warnings)
	}
	for _, c := range []struct{ name, tpl, code string }{
		{"required on missing", `{{issue.nothing|required}}`, CodeMissing},
		{"required on empty", `{{issue.empty|required}}`, CodeMissing},
		{"unknown namespace", `{{bogus.x}}`, CodeUnknownNS},
		{"provider failure", `{{issue.broken}}`, CodeProvider},
	} {
		t.Run(c.name, func(t *testing.T) {
			env, _, p := newEnv(t)
			p.fail = "issue.broken"
			_, err := mustParse(t, c.tpl).Eval(env, SinkText)
			if codeOf(err) != c.code {
				t.Fatalf("code %q, want %q", codeOf(err), c.code)
			}
		})
	}
}

func TestUnknownSinkRefused(t *testing.T) {
	env, _, _ := newEnv(t)
	if _, err := mustParse(t, `a`).Eval(env, Sink("xml")); codeOf(err) != CodeSyntax {
		t.Fatal("unknown sink must be refused")
	}
	if _, err := ParseSink("xml"); err == nil {
		t.Fatal("ParseSink must refuse xml")
	}
	if s, err := ParseSink("slack"); err != nil || s != SinkSlack {
		t.Fatal("ParseSink must accept slack")
	}
}

func TestOutputLimit(t *testing.T) {
	env, _, p := newEnv(t)
	p.vals["issue.big"] = Str(repeat("x", 40*1024))
	_, err := mustParse(t, `{{issue.big}}{{issue.big}}`).Eval(env, SinkText)
	if codeOf(err) != CodeLimit {
		t.Fatalf("80 KB output must be refused, got %v", err)
	}
	env, _, p = newEnv(t)
	p.vals["issue.big"] = Str(repeat("x", 40*1024))
	if res, err := mustParse(t, `{{issue.big}}`).Eval(env, SinkText); err != nil || len(res.Text) != 40*1024 {
		t.Fatalf("40 KB output must pass: %v", err)
	}
}

func TestInputBombRefused(t *testing.T) {
	env, _, p := newEnv(t)
	p.vals["issue.huge"] = Str(repeat("x", MaxInputBytes+1))
	if _, err := mustParse(t, `{{issue.huge|truncate:3}}`).Eval(env, SinkText); codeOf(err) != CodeLimit {
		t.Fatal("a value over 1 MiB must be refused")
	}
	deep := Str("x")
	for i := 0; i < MaxValueDepth+2; i++ {
		deep = List(deep)
	}
	p.vals["issue.deep"] = deep
	if _, err := mustParse(t, `{{issue.deep}}`).Eval(env, SinkText); codeOf(err) != CodeLimit {
		t.Fatal("a value nested too deep must be refused")
	}
}

func TestHundredExpressionsEvaluate(t *testing.T) {
	res, err := evalText(t, repeat(`{{issue.key}}`, 100), SinkText)
	if err != nil || res.Text != repeat("DQ-12", 100) {
		t.Fatalf("got %d bytes, %v", len(res.Text), err)
	}
}

func TestRenderConvenience(t *testing.T) {
	env, _, _ := newEnv(t)
	out, warns, err := Render(`k={{issue.key}} m={{issue.nothing}}`, env, SinkText)
	if err != nil || out != "k=DQ-12 m=" || len(warns) != 1 {
		t.Fatalf("%q %v %v", out, warns, err)
	}
	if _, _, err := Render(`{{`, env, SinkText); codeOf(err) != CodeSyntax {
		t.Fatal("Render must surface parse errors")
	}
}
