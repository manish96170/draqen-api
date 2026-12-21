package filter

import (
	"strings"
	"testing"
)

func TestQLErrorsLimits(t *testing.T) {
	deep := strings.Repeat("(", 7) + "x" + strings.Repeat(")", 7)
	if got := dump(Parse(EntityIssue, deep, ParseOpts{}).Diagnostics); got != "ql.too_deep 6-7" {
		t.Errorf("deep: %s", got)
	}
	ok := strings.Repeat("(", 6) + "x" + strings.Repeat(")", 6)
	if got := dump(Parse(EntityIssue, ok, ParseOpts{}).Diagnostics); got != "" {
		t.Errorf("6 levels must pass: %s", got)
	}
	many := strings.Repeat("x ", 51)
	if got := dump(Parse(EntityIssue, many, ParseOpts{}).Diagnostics); got != "ql.too_complex 100-102" {
		t.Errorf("terms: %s", got)
	}
	if got := dump(Parse(EntityIssue, strings.Repeat("a", 8200), ParseOpts{}).Diagnostics); got != "ql.too_complex 8192-8200" {
		t.Errorf("length: %s", got)
	}
	if got := Parse("nope", "x", ParseOpts{}).Diagnostics; len(got) != 1 {
		t.Errorf("entity: %v", got)
	}
}

func TestQLErrorsViewerRules(t *testing.T) {
	cust := Ctx{MemberType: "customer"}
	r := Parse(EntityIssue, `title:x assignee:me priority:1`, ParseOpts{Viewer: &cust})
	if got := dump(r.Diagnostics); got != "ql.field_forbidden 8-16" {
		t.Errorf("customer: %s", got)
	}
	if string(Canonical(r.AST)) != `{"priority":{"eq":1},"title":{"containsIgnoreCase":"x"}}` {
		t.Errorf("partial ast: %s", Canonical(r.AST))
	}
	staff := Ctx{MemberType: "internal", Has: func(a string) bool { return false }}
	if got := dump(Parse(EntityCustomer, `arr_cents>1`, ParseOpts{Viewer: &staff}).Diagnostics); got != "ql.field_forbidden 0-9" {
		t.Errorf("atom: %s", got)
	}
	if got := dump(Parse(EntityCustomer, `arr_cents>1`, ParseOpts{}).Diagnostics); got != "" {
		t.Errorf("no viewer means no viewer rules: %s", got)
	}
	// a forbidden field is not offered as a did-you-mean suggestion
	if got := Parse(EntityIssue, `assigne:x`, ParseOpts{Viewer: &cust}).Diagnostics; len(got) != 1 || len(got[0].Suggestions) != 0 {
		t.Errorf("suggestions leak forbidden fields: %+v", got)
	}
}

func TestQLCustomFields(t *testing.T) {
	defs := fakeCustom{"area": {Type: "text", Viewable: true}, "n": {Type: "number", Viewable: true}, "old": {Type: "text", Viewable: true, Archived: true}, "secret": {Type: "text"}}
	o := ParseOpts{Custom: defs}
	for q, want := range map[string]string{
		`cf.area:x`: `{"custom_fields.area":{"containsIgnoreCase":"x"}}`, `custom_fields.n>3`: `{"custom_fields.n":{"gt":3}}`, `CF.AREA:x`: `{"custom_fields.area":{"containsIgnoreCase":"x"}}`,
	} {
		if r := Parse(EntityIssue, q, o); len(r.Diagnostics) > 0 || string(Canonical(r.AST)) != want {
			t.Errorf("%q: %s %v", q, Canonical(r.AST), r.Diagnostics)
		}
	}
	if got := dump(Parse(EntityIssue, `cf.old:x`, o).Diagnostics); got != "ql.unknown_field 0-6" {
		t.Errorf("archived: %s", got)
	}
	if got := dump(Parse(EntityIssue, `cf.secret:x`, ParseOpts{Custom: defs, Viewer: &Ctx{MemberType: "internal"}}).Diagnostics); got != "ql.field_forbidden 0-9" {
		t.Errorf("not viewable: %s", got)
	}
	text, err := Print(EntityIssue, AST{"custom_fields.area": map[string]any{"containsIgnoreCase": "x"}}, PrintOpts{Custom: defs})
	if err != nil || text != "cf.area:x" {
		t.Errorf("print custom: %q %v", text, err)
	}
	if _, err := Print(EntityIssue, AST{"custom_fields.area": map[string]any{"containsIgnoreCase": "x"}}, PrintOpts{}); err == nil {
		t.Error("custom field without definitions must not print")
	}
}
