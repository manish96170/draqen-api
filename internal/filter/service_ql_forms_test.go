package filter

import (
	"encoding/json"
	"strings"
	"testing"
)

// formCases are the shapes that had no text form before F07 8.4.5a (the old knownUnprintable list) plus the new `with` forms. Each prints
// to the given text and parses back to the same normal form; they are the fixtures listed for F07-U10.
var formCases = []struct{ name, ast, text string }{
	{"empty in", `{"priority":{"in":[]}}`, `priority.in:()`},
	{"empty nin", `{"priority":{"nin":[]}}`, `priority.nin:()`},
	{"one element in", `{"priority":{"in":[1]}}`, `priority.in:1`},
	{"one element nin", `{"priority":{"nin":[1]}}`, `priority.nin:1`},
	{"title contains", `{"title":{"contains":"x"}}`, `title.rcontains:x`},
	{"title notContains", `{"title":{"notContains":"x"}}`, `-title.rcontains:x`},
	{"empty some", `{"assignee":{"some":{}}}`, `assignee.some:()`},
	{"empty none", `{"assignee":{"none":{}}}`, `assignee.none:()`},
	{"empty every", `{"assignee":{"every":{}}}`, `assignee.every:()`},
	{"empty state", `{"state":{}}`, `state:()`},
	{"empty relation object", `{"assignee":{}}`, `assignee:()`},
	{"direct eq", `{"state":{"eq":"x"}}`, `state.eq:x`},
	{"direct neq", `{"state":{"neq":"x"}}`, `state.neq:x`},
	{"direct in", `{"state":{"in":["a","b"]}}`, `state.in:a,b`},
	{"direct nin", `{"state":{"nin":["x","y"]}}`, `state.nin:x,y`},
	{"direct nin one", `{"state":{"nin":["x"]}}`, `state.nin:x`},
	{"direct in empty", `{"state":{"in":[]}}`, `state.in:()`},
	{"direct nin empty", `{"state":{"nin":[]}}`, `state.nin:()`},
	{"direct in to-many", `{"assignee":{"in":["a","b"]}}`, `assignee.in:a,b`},
	{"direct value with comma", `{"state":{"in":["a,b","c"]}}`, `state.in:"a,b",c`},
	{"direct eq me is literal", `{"assignee":{"eq":"me"}}`, `assignee.eq:me`},
	{"comparator plus quantifier", `{"assignee":{"eq":"x","some":{"name":{"eq":"a"}}}}`, `assignee.with:(.eq:x .some:(name=a))`},
	{"some plus none", `{"assignee":{"some":{"name":{"eq":"a"}},"none":{"name":{"eq":"b"}}}}`, `assignee.with:(.none:(name=b) .some:(name=a))`},
	{"null plus nested", `{"state":{"null":false,"type":{"eq":"started"}}}`, `state.with:(.null:false type:started)`},
	{"comparator plus empty some", `{"assignee":{"eq":"x","some":{}}}`, `assignee.with:(.eq:x .some:())`},
	{"with in members", `{"assignee":{"in":[],"nin":["a","b"],"some":{}}}`, `assignee.with:(.in:() .nin:a,b .some:())`},
}

func TestQLFormsPrintAndRoundTrip(t *testing.T) {
	for _, c := range formCases {
		var a AST
		if err := json.Unmarshal([]byte(c.ast), &a); err != nil {
			t.Fatal(err)
		}
		if _, probs := Validate(Ctx{MemberType: "internal"}, EntityIssue, a); len(probs) > 0 && !strings.Contains(c.name, "title") {
			t.Errorf("%s: not valid: %v", c.name, probs)
		}
		text, err := Print(EntityIssue, a, PrintOpts{})
		if err != nil || text != c.text {
			t.Errorf("%s: printed %q (%v), want %q", c.name, text, err, c.text)
			continue
		}
		back := Parse(EntityIssue, text, ParseOpts{})
		if len(back.Diagnostics) > 0 || string(Canonical(back.AST)) != string(Canonical(Normalize(a))) {
			t.Errorf("%s: %q parses to %s (%v)", c.name, text, Canonical(back.AST), back.Diagnostics)
		}
	}
}

// Spellings that are errors (negative cases of F07 8.4.5a).
func TestQLFormsErrors(t *testing.T) {
	runErrors(t, EntityIssue, []errCase{
		{`assignee.with:()`, `ql.empty_group 14-16`, `{}`},
		{`state.eq:a,b`, `ql.bad_operator_for_type 11-12`, `{}`},
		{`state.eq>a`, `ql.bad_operator_for_type 0-9`, `{}`},
		{`assignee.some:(a.some:(name=x))`, `ql.unknown_field 15-21`, `{}`},
		{`priority.with:(.eq:1)`, `ql.bad_operator_for_type 0-15`, `{}`},
		{`assignee.with:(.eq:x .eq:y)`, `ql.unexpected_token 21-25`, `{"assignee":{"eq":"x"}}`},
	})
}

func TestQLWithOneMemberReadsBack(t *testing.T) {
	r := Parse(EntityIssue, `assignee.with:(.eq:x)`, ParseOpts{})
	if len(r.Diagnostics) > 0 || string(Canonical(r.AST)) != `{"assignee":{"eq":"x"}}` {
		t.Fatalf("%s %v", Canonical(r.AST), r.Diagnostics)
	}
	if text, _ := Print(EntityIssue, r.AST, PrintOpts{}); strings.Contains(text, "with") {
		t.Fatalf("one member must use the direct form: %q", text)
	}
}

// `with` is reserved as a nested field name: no related entity has one.
func TestQLNoNestedFieldNamedWith(t *testing.T) {
	for name, fs := range nestedRegistries {
		if _, ok := find(fs, withMod); ok {
			t.Errorf("nested registry %s has a field named with", name)
		}
	}
	for _, e := range []Entity{EntityIssue, EntityProject, EntityCustomer} {
		if _, ok := Lookup(e, withMod); ok {
			t.Errorf("registry %s has a field named with", e)
		}
	}
}

func TestQLCustomKeyNamedLikeModifier(t *testing.T) {
	sc := qscope{custom: true, defs: fakeCustom{"in": {Type: "number", Viewable: true}, "eq": {Type: "number", Viewable: true}, "with": {Type: "number", Viewable: true}}}
	for _, k := range []string{"in", "eq", "with"} {
		if _, _, mod, st := sc.resolve("cf." + k); st != lkFound || mod != "" {
			t.Errorf("cf.%s: status %d mod %q", k, st, mod)
		}
	}
}

func TestQLChainsMixingWithAndQuantifiers(t *testing.T) {
	ok := []string{
		`children.some:(children.some:(priority:1))`,
		`children.with:(.eq:x .some:(children.with:(.null:false priority:1)))`,
		`children.with:(.some:(children.with:(.some:(children.with:(.none:() priority:1)))))`,
	}
	for _, q := range ok {
		r := Parse(EntityIssue, q, ParseOpts{})
		if len(r.Diagnostics) > 0 {
			t.Errorf("%q: %v", q, r.Diagnostics)
			continue
		}
		if text, err := Print(EntityIssue, r.AST, PrintOpts{}); err == nil {
			if again := Parse(EntityIssue, text, ParseOpts{}); string(Canonical(again.AST)) != string(Canonical(r.AST)) {
				t.Errorf("%q: printed %q changes the filter", q, text)
			}
		}
	}
	deep := `priority:1`
	for i := 0; i < 7; i++ {
		deep = "children.with:(.null:false " + deep + ")"
	}
	r := Parse(EntityIssue, deep, ParseOpts{})
	if len(r.Diagnostics) == 0 || r.Diagnostics[0].Code != QLTooDeep {
		t.Errorf("7 levels: %v", r.Diagnostics)
	}
	six := `priority:1`
	for i := 0; i < 6; i++ {
		six = "children.with:(.null:false " + six + ")"
	}
	if r := Parse(EntityIssue, six, ParseOpts{}); len(r.Diagnostics) > 0 {
		t.Errorf("6 chained: %v", r.Diagnostics)
	}
	runErrors(t, EntityIssue, []errCase{
		{`children.some:(children.some:(children.some:(children.some:(children.some:(children.some:(children.some:(priority:1)))))))`, `ql.too_deep 104-105`, `{}`},
	})
}
