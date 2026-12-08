package smart

import "testing"

type testTaints map[string]Taint

func (m testTaints) Taint(p []Seg) (Taint, bool) {
	t, ok := m[PathString(p)]
	return t, ok
}

func TestCheckTaintPublish(t *testing.T) {
	tx := testTaints{"issue.key": CustomerSafe, "issue.description_text": Internal, "trigger.comment.body": Internal}
	cases := []struct {
		name, tpl string
		external  bool
		codes     []string
	}{
		{"safe external", `{{issue.key}}`, true, nil},
		{"internal internal", `{{issue.description_text}}`, false, nil},
		{"internal external", `{{issue.description_text}}`, true, []string{CodeInternalToExternal}},
		{"internal behind filters", `{{issue.description_text|upper|truncate:3}}`, true, []string{CodeInternalToExternal}},
		{"internal behind default", `{{trigger.comment.body|default:"x"}}`, true, []string{CodeInternalToExternal}},
		{"unknown leaf", `{{issue.nope}}`, false, []string{CodeUnknownField}},
		{"unknown leaf external", `{{issue.nope}}`, true, []string{CodeUnknownField}},
		{"two findings in order", `{{issue.description_text}} {{issue.nope}} {{issue.key}}`, true, []string{CodeInternalToExternal, CodeUnknownField}},
		{"index paths reach the registry", `{{issue.key[0]}}`, false, []string{CodeUnknownField}},
	}
	for _, c := range cases {
		t.Run(c.name, func(t *testing.T) {
			errs := mustParse(t, c.tpl).CheckTaint(tx, c.external)
			if len(errs) != len(c.codes) {
				t.Fatalf("%d findings %v, want %v", len(errs), errs, c.codes)
			}
			for i, e := range errs {
				if e.Code != c.codes[i] {
					t.Fatalf("finding %d is %s, want %s", i, e.Code, c.codes[i])
				}
			}
		})
	}
}

func TestCheckNamespaces(t *testing.T) {
	tpl := mustParse(t, `{{issue.key}} {{bogus.x}} {{param.p}} {{now}}`)
	if errs := tpl.CheckNamespaces(false); len(errs) != 2 || errs[0].Path != "bogus.x" || errs[1].Path != "param.p" {
		t.Fatalf("got %v", errs)
	}
	if errs := tpl.CheckNamespaces(true); len(errs) != 1 || errs[0].Code != CodeUnknownNS {
		t.Fatalf("param must be allowed in templates: %v", errs)
	}
}

func extEnv(t *testing.T) *Env {
	env, _, _ := newEnv(t)
	env.External = true
	return env
}

func TestRuntimeRefusesInternalInExternalSink(t *testing.T) {
	for _, tpl := range []string{
		`{{issue.description_text}}`, `{{issue.description_text|upper}}`, `{{issue.description_text|truncate:2}}`,
		`{{issue.description_text|default:"x"}}`, `{{issue.description_text|json}}`, `{{issue.description_text|html_escape}}`,
		`{{issue.description_text|urlencode}}`, `{{issue.description_text|size}}`, `{{issue.internal_list|join:","}}`,
		`{{issue.internal_list|first}}`, `{{issue.internal_list|last}}`, `{{issue.internal_list}}`, `{{issue.internal_num}}`,
		`x {{issue.key}} {{issue.description_text}}`, `{{vars.tainted_items[0].child}}`, `{{vars.items[0].hidden}}`, `{{trigger.comment.body}}`,
	} {
		t.Run(tpl, func(t *testing.T) {
			if _, err := mustParse(t, tpl).Eval(extEnv(t), SinkText); codeOf(err) != CodeInternalToExternal {
				t.Fatalf("must be refused, got %v", err)
			}
		})
	}
}

func TestRuntimeAllowsCustomerSafeInExternalSink(t *testing.T) {
	for _, tpl := range []string{`{{issue.key}}`, `{{issue.labels|join:","}}`, `{{vars.items[0].open}}`, `{{issue.number}}`, `{{issue.nothing|default:"x"}}`} {
		if _, err := mustParse(t, tpl).Eval(extEnv(t), SinkText); err != nil {
			t.Fatalf("%s: %v", tpl, err)
		}
	}
}

func TestDefaultLiteralReplacesInternalMissing(t *testing.T) {
	env := extEnv(t)
	env.Provider.(*mapProvider).vals["issue.description_text"] = Str("").WithTaint(Internal)
	res, err := mustParse(t, `{{issue.description_text|default:"none"}}`).Eval(env, SinkText)
	if err != nil || res.Text != "none" || res.Taint != CustomerSafe {
		t.Fatalf("the literal is customer_safe: %+v %v", res, err)
	}
}

func TestResultTaint(t *testing.T) {
	cases := map[string]Taint{
		`plain`: CustomerSafe, `{{issue.key}}`: CustomerSafe, `{{issue.description_text}}`: Internal,
		`a {{issue.key}} b {{issue.description_text}}`: Internal, `{{issue.internal_list|first}}`: Internal,
		`{{issue.description_text|size}}`: Internal, `{{vars.items[0].open}}`: CustomerSafe, `{{vars.items[0].hidden}}`: Internal,
		`{{vars.items}}`: Internal, `{{issue.nothing}}`: CustomerSafe,
	}
	for tpl, want := range cases {
		res, err := evalText(t, tpl, SinkText)
		if err != nil || res.Taint != want {
			t.Fatalf("%q: taint %d (%v), want %d", tpl, res.Taint, err, want)
		}
	}
}

// Every filter keeps the taint of its input, whatever it does with the value.
func TestEveryFilterKeepsTaint(t *testing.T) {
	args := map[string]string{
		"default": `:"x"`, "truncate": `:2`, "join": `:","`, "date": `:"YYYY"`, "plus_duration": `:"P1D"`,
	}
	values := []string{"issue.description_text", "issue.internal_list", "issue.internal_num"}
	for name := range filterTable {
		for _, v := range valuesFor(name, values) {
			res, err := evalText(t, `{{`+v+`|`+name+args[name]+`}}`, SinkText)
			if err != nil || res.Taint != Internal {
				t.Fatalf("filter %s on %s: taint %d (%v)", name, v, res.Taint, err)
			}
		}
	}
	if len(filterTable) != 17 {
		t.Fatalf("filter set changed (%d): extend this test and F18 8.5 together", len(filterTable))
	}
}

// valuesFor: date filters only produce a value from a time; on other inputs they yield missing and leak nothing.
func valuesFor(filter string, values []string) []string {
	if filter == "date" || filter == "plus_duration" {
		return []string{"issue.internal_time"}
	}
	return values
}
