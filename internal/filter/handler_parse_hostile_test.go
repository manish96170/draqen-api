package filter_test

import (
	"net/http"
	"strings"
	"testing"

	"github.com/manish96170/draqen-api/internal/filter"
	"github.com/manish96170/draqen-api/internal/platform/testkit"
)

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
