package filter_test

import (
	"net/http"
	"strings"
	"testing"

	"github.com/manish96170/draqen-api/internal/filter"
	"github.com/manish96170/draqen-api/internal/platform/testkit"
)

func parse(t *testing.T, s *testkit.Server, a testkit.TestActor, body any) (int, filter.ParseResponse) {
	t.Helper()
	r := s.Do(t, a, "POST", "/v1/filters/parse", body)
	var out filter.ParseResponse
	if r.Status == http.StatusOK {
		r.JSON(t, &out)
	}
	return r.Status, out
}

func TestParseSampleTexts(t *testing.T) {
	s := server(t, &testkit.Authorizer{})
	me := s.Member(t, s.Workspace("alpha", "active"), "internal")
	for _, c := range []struct{ text, canon string }{
		{`priority:high`, `priority:2`},
		{`assignee:me -label:bug`, ``},
		{`state.type:started OR state.type:completed`, ``},
		{`(priority:1 OR priority:2) title:"a b"`, ``},
		{`priority.in:()`, `priority.in:()`},
		{`has:assignee`, ``},
		{``, ``},
	} {
		code, out := parse(t, s, me, map[string]any{"entity_type": "issue", "text": c.text})
		if code != http.StatusOK || len(out.Diagnostics) != 0 || out.RegistryVersion == "" {
			t.Fatalf("%q: %d %+v", c.text, code, out)
		}
		if c.text != "" && (out.FilterHash == "" || out.Text == "") {
			t.Errorf("%q: no hash or text: %+v", c.text, out)
		}
		if out.Text != "" {
			code, again := parse(t, s, me, map[string]any{"entity_type": "issue", "text": out.Text})
			if code != 200 || again.FilterHash != out.FilterHash || again.Text != out.Text {
				t.Errorf("%q: printed text does not round trip: %+v", c.text, again)
			}
		}
		if c.canon != "" && out.Text != c.canon {
			t.Errorf("%q: text %q want %q", c.text, out.Text, c.canon)
		}
	}
}

func TestParseDeterministic(t *testing.T) {
	s := server(t, &testkit.Authorizer{})
	me := s.Member(t, s.Workspace("alpha", "active"), "internal")
	body := map[string]any{"entity_type": "issue", "text": `title:x priority:high unknownfield:3 (`}
	a := s.Do(t, me, "POST", "/v1/filters/parse", body)
	b := s.Do(t, me, "POST", "/v1/filters/parse", body)
	if a.Status != 200 || string(a.Body) != string(b.Body) {
		t.Fatalf("not deterministic: %s | %s", a.Body, b.Body)
	}
}

func TestParseDiagnosticsKeepPartialAST(t *testing.T) {
	s := server(t, &testkit.Authorizer{})
	me := s.Member(t, s.Workspace("alpha", "active"), "internal")
	code, out := parse(t, s, me, map[string]any{"entity_type": "issue", "text": `priority:high nosuchfield:1 "open`})
	if code != 200 || len(out.Diagnostics) < 2 {
		t.Fatalf("%d %+v", code, out)
	}
	seen := map[string]int{}
	for _, d := range out.Diagnostics {
		seen[d.Code] = d.Start
		if !strings.HasPrefix(d.Code, "ql.") || d.End < d.Start {
			t.Errorf("bad diag %+v", d)
		}
	}
	if p, ok := seen[filter.QLUnknownField]; !ok || p != 14 {
		t.Errorf("unknown field diag: %v", seen)
	}
	if _, ok := seen[filter.QLUnterminatedString]; !ok {
		t.Errorf("no unterminated string: %v", seen)
	}
	if out.AST == nil || out.FilterHash != "" || out.Text != "" {
		t.Errorf("partial ast without hash and text expected: %+v", out)
	}
}

func TestParseASTToText(t *testing.T) {
	s := server(t, &testkit.Authorizer{})
	me := s.Member(t, s.Workspace("alpha", "active"), "internal")
	code, out := parse(t, s, me, map[string]any{"entity_type": "issue", "ast": map[string]any{"priority": map[string]any{"eq": 2}}})
	if code != 200 || out.Text != "priority:2" || out.FilterHash == "" || len(out.Diagnostics) != 0 {
		t.Fatalf("%d %+v", code, out)
	}
	code, out = parse(t, s, me, map[string]any{"entity_type": "issue", "ast": map[string]any{"nosuch": map[string]any{"eq": 2}}})
	if code != 200 || len(out.Diagnostics) != 1 || out.Diagnostics[0].Code != filter.CodeUnknownField || out.AST != nil {
		t.Fatalf("%d %+v", code, out)
	}
}

func TestParseBodyErrors(t *testing.T) {
	s := server(t, &testkit.Authorizer{})
	me := s.Member(t, s.Workspace("alpha", "active"), "internal")
	big := strings.Repeat("a", filter.MaxQueryLength+1)
	for name, c := range map[string]struct {
		body any
		want int
	}{
		"both":          {map[string]any{"entity_type": "issue", "text": "a", "ast": map[string]any{}}, 400},
		"neither":       {map[string]any{"entity_type": "issue"}, 400},
		"bad entity":    {map[string]any{"entity_type": "nope", "text": "a"}, 400},
		"unknown key":   {map[string]any{"entity_type": "issue", "text": "a", "x": 1}, 400},
		"oversize":      {map[string]any{"entity_type": "issue", "text": big}, 400},
		"not json":      {`{"entity_type":`, 400},
		"wrong type":    {map[string]any{"entity_type": "issue", "text": 5}, 400},
		"invalid utf8":  {"{\"entity_type\":\"issue\",\"text\":\"\xff\"}", 400},
		"huge body":     {strings.Repeat("x", 200<<10), 413},
		"nil body":      {nil, 400},
		"max length ok": {map[string]any{"entity_type": "issue", "text": strings.Repeat("a", filter.MaxQueryLength)}, 200},
	} {
		if r := s.Do(t, me, "POST", "/v1/filters/parse", c.body); r.Status != c.want {
			t.Errorf("%s: %d %.200s", name, r.Status, r.Body)
		}
	}
}

func TestParseHostileTexts(t *testing.T) {
	s := server(t, &testkit.Authorizer{})
	me := s.Member(t, s.Workspace("alpha", "active"), "internal")
	for name, text := range map[string]string{
		"nul":         "title:a\x00b priority:1",
		"deep parens": strings.Repeat("(", 5000) + "priority:1" + strings.Repeat(")", 5000),
		"many terms":  strings.Repeat("priority:1 ", 700),
		"many ors":    strings.Repeat("priority:1 OR ", 600) + "priority:2",
		"confusable":  "ｐriority:high \u202Etitle:x \u200bpriority:1 аssignee:me",
		"astral":      "title:😀😀😀 \U0001F600:x",
		"only quote":  strings.Repeat(`"`, 4000),
		"bad utf8":    "title:\xff\xfe",
	} {
		r := s.Do(t, me, "POST", "/v1/filters/parse", map[string]any{"entity_type": "issue", "text": text})
		if r.Status != 200 && r.Status != 400 {
			t.Errorf("%s: %d %.200s", name, r.Status, r.Body)
			continue
		}
		if r.Status == 200 {
			var out filter.ParseResponse
			r.JSON(t, &out)
			if len(out.Diagnostics) > 50 {
				t.Errorf("%s: %d diagnostics", name, len(out.Diagnostics))
			}
			for _, d := range out.Diagnostics {
				if d.Start < 0 || d.End < d.Start || d.End > len(text)+1 {
					t.Errorf("%s: span %d-%d outside the text", name, d.Start, d.End)
				}
			}
		}
	}
}

func TestParseDepthAndTermLimits(t *testing.T) {
	s := server(t, &testkit.Authorizer{})
	me := s.Member(t, s.Workspace("alpha", "active"), "internal")
	deep := strings.Repeat("(", 8) + "priority:1" + strings.Repeat(")", 8)
	_, out := parse(t, s, me, map[string]any{"entity_type": "issue", "text": deep})
	var found bool
	for _, d := range out.Diagnostics {
		found = found || d.Code == filter.QLTooDeep
	}
	if !found {
		t.Errorf("no ql.too_deep: %+v", out.Diagnostics)
	}
	_, out = parse(t, s, me, map[string]any{"entity_type": "issue", "text": strings.Repeat("priority:1 ", 60)})
	found = false
	for _, d := range out.Diagnostics {
		found = found || d.Code == filter.QLTooComplex
	}
	if !found {
		t.Errorf("no ql.too_complex: %+v", out.Diagnostics)
	}
}

func TestParseHiddenFieldLooksUnknownOnlyWhereTheCodeSays(t *testing.T) {
	gate := &testkit.Authorizer{}
	gate.DenyAtoms("customer.financial.read")
	s := server(t, gate)
	me := s.Member(t, s.Workspace("alpha", "active"), "internal")
	_, hidden := parse(t, s, me, map[string]any{"entity_type": "customer", "text": `arr_cents>1`})
	if len(hidden.Diagnostics) != 1 || hidden.Diagnostics[0].Code != filter.QLFieldForbidden {
		t.Fatalf("%+v", hidden.Diagnostics)
	}
	for _, d := range hidden.Diagnostics {
		for _, sg := range d.Suggestions {
			if strings.Contains(sg.Text, "arr_cents") || strings.Contains(sg.Text, "contract_end") {
				t.Errorf("suggestion %q names a hidden field", sg.Text)
			}
		}
	}
	_, near := parse(t, s, me, map[string]any{"entity_type": "customer", "text": `arr_centz>1`})
	for _, d := range near.Diagnostics {
		for _, sg := range d.Suggestions {
			if strings.Contains(sg.Text, "arr_cents") {
				t.Errorf("did-you-mean offers the hidden field: %q", sg.Text)
			}
		}
	}
}

func TestParseCustomerSeesOnlyFilterableFields(t *testing.T) {
	s := server(t, &testkit.Authorizer{})
	cu := s.Member(t, s.Workspace("alpha", "active"), "customer")
	_, out := parse(t, s, cu, map[string]any{"entity_type": "issue", "text": `title:x assignee:me`})
	if len(out.Diagnostics) != 1 || out.Diagnostics[0].Code != filter.QLFieldForbidden {
		t.Fatalf("%+v", out.Diagnostics)
	}
	_, out = parse(t, s, cu, map[string]any{"entity_type": "issue", "text": `cf.secret:x`})
	if len(out.Diagnostics) != 1 || out.Diagnostics[0].Code == "" {
		t.Fatalf("%+v", out.Diagnostics)
	}
}

func TestParseCustomFieldHiddenIsUnknown(t *testing.T) {
	defs := fakeDefs{{Key: "area", Type: "text"}}
	s := serverWith(t, &testkit.Authorizer{}, defs)
	me := s.Member(t, s.Workspace("alpha", "active"), "internal")
	_, vis := parse(t, s, me, map[string]any{"entity_type": "issue", "text": `cf.area:x`})
	if len(vis.Diagnostics) != 0 || vis.AST == nil {
		t.Fatalf("%+v", vis)
	}
	_, gone := parse(t, s, me, map[string]any{"entity_type": "issue", "text": `cf.hiddenone:x`})
	if len(gone.Diagnostics) != 1 || gone.Diagnostics[0].Code != filter.QLUnknownField {
		t.Fatalf("a custom field outside the viewer's list must be unknown: %+v", gone.Diagnostics)
	}
}

func TestParseAuthn(t *testing.T) {
	s := server(t, &testkit.Authorizer{})
	if r := s.Do(t, testkit.TestActor{}, "POST", "/v1/filters/parse", map[string]any{"entity_type": "issue", "text": "a"}); r.Status != http.StatusUnauthorized {
		t.Errorf("anonymous: %d", r.Status)
	}
}
