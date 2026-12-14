package fieldcfg_test

import (
	"encoding/json"
	"testing"

	"github.com/google/uuid"

	"github.com/manish96170/draqen-api/internal/fieldcfg"
	"github.com/manish96170/draqen-api/internal/gates"
)

func reqRows() []fieldcfg.Row {
	cat := []string{"completed"}
	return []fieldcfg.Row{
		{Field: "custom:onc", RequiredMode: sp("on_create")},
		{Field: "custom:alw", RequiredMode: sp("always")},
		{Field: "custom:trn", RequiredMode: sp("on_transition"), RequiredStatusCategories: cat},
		{Field: "custom:sid", RequiredMode: sp("on_transition"), RequiredStatusIDs: []uuid.UUID{done}},
		{Field: "custom:nev", RequiredMode: sp("never")},
	}
}

func reqSvc() *fieldcfg.Service {
	var defs []fieldcfg.CustomDef
	for _, k := range []string{"onc", "alw", "trn", "sid", "nev"} {
		defs = append(defs, fieldcfg.CustomDef{Key: k, Type: "text"})
	}
	defs = append(defs, fieldcfg.CustomDef{Key: "arch", Type: "text", Archived: true})
	rows := append(reqRows(), fieldcfg.Row{Field: "custom:arch", RequiredMode: sp("always")})
	return svc(rows, defs...)
}

func fieldsOf(m []gates.Missing) []string {
	var o []string
	for _, x := range m {
		if x.Reason != "required" {
			o = append(o, "BAD:"+x.Reason)
		}
		o = append(o, x.Field)
	}
	return o
}

func TestMissingMatrix(t *testing.T) {
	full := state("builtin:title", `"t"`, "builtin:status", `"s"`, "builtin:issue_type", `"i"`)
	cases := map[string]struct {
		in   fieldcfg.RequirementInput
		want []string
	}{
		"create, nothing set": {fieldcfg.RequirementInput{Create: true, After: full}, []string{"custom:onc", "custom:alw"}},
		"create into matching category": {fieldcfg.RequirementInput{Create: true, StatusCategory: "completed", After: full},
			[]string{"custom:onc", "custom:alw", "custom:trn"}},
		"create into matching status id": {fieldcfg.RequirementInput{Create: true, StatusID: done, After: full},
			[]string{"custom:onc", "custom:alw", "custom:sid"}},
		"update without status change": {fieldcfg.RequirementInput{After: full}, []string{"custom:alw"}},
		"update, transition to category": {fieldcfg.RequirementInput{StatusChanged: true, StatusCategory: "completed", After: full},
			[]string{"custom:alw", "custom:trn"}},
		"update, transition to other category": {fieldcfg.RequirementInput{StatusChanged: true, StatusCategory: "started", After: full}, []string{"custom:alw"}},
		"category given but no change":         {fieldcfg.RequirementInput{StatusCategory: "completed", After: full}, []string{"custom:alw"}},
		"all set": {fieldcfg.RequirementInput{Create: true, StatusCategory: "completed", StatusID: done,
			After: state("builtin:title", `"t"`, "builtin:status", `"s"`, "builtin:issue_type", `"i"`, "custom:onc", `0`, "custom:alw", `false`, "custom:trn", `"x"`, "custom:sid", `["a"]`)}, nil},
		"empty string, null and empty array are empty": {fieldcfg.RequirementInput{After: state("builtin:title", `"t"`, "builtin:status", `"s"`, "builtin:issue_type", `"i"`, "custom:alw", `""`)},
			[]string{"custom:alw"}},
	}
	for name, c := range cases {
		t.Run(name, func(t *testing.T) {
			c.in.Workspace, c.in.TeamID, c.in.IssueTypeID = ws, team, &typ
			got, err := reqSvc().Missing(bg, nil, c.in)
			if err != nil {
				t.Fatal(err)
			}
			if g := fieldsOf(got); len(g) != len(c.want) || (len(g) > 0 && !sameSet(g, c.want)) {
				t.Fatalf("got %v want %v", g, c.want)
			}
		})
	}
}

func sameSet(a, b []string) bool {
	m := map[string]int{}
	for _, x := range a {
		m[x]++
	}
	for _, x := range b {
		m[x]--
	}
	for _, v := range m {
		if v != 0 {
			return false
		}
	}
	return true
}

func TestMissingBuiltinTitleAlways(t *testing.T) {
	got, _ := reqSvc().Missing(bg, nil, fieldcfg.RequirementInput{Workspace: ws, TeamID: team, After: state("builtin:status", `"s"`, "builtin:issue_type", `"i"`, "custom:alw", `"x"`)})
	if g := fieldsOf(got); len(g) != 1 || g[0] != "builtin:title" {
		t.Fatalf("%v", g)
	}
}

func TestMissingBeforeLetsUntouchedEmptyPass(t *testing.T) {
	base := state("builtin:title", `"t"`, "builtin:status", `"s"`, "builtin:issue_type", `"i"`)
	in := fieldcfg.RequirementInput{Workspace: ws, TeamID: team, Before: base, After: base}
	if got, _ := reqSvc().Missing(bg, nil, in); len(got) != 0 {
		t.Fatalf("legacy empty value blocked an unrelated edit: %v", got)
	}
	in.Before = state("builtin:title", `"t"`, "builtin:status", `"s"`, "builtin:issue_type", `"i"`, "custom:alw", `"was set"`)
	if got, _ := reqSvc().Missing(bg, nil, in); len(got) != 1 {
		t.Fatalf("clearing must be reported: %v", got)
	}
}

func TestMissingNeedsReader(t *testing.T) {
	if _, err := (&fieldcfg.Service{Loader: fakeLoader{}}).Missing(bg, nil, fieldcfg.RequirementInput{}); err == nil {
		t.Fatal("expected error")
	}
}

func TestRequirementsAdapter(t *testing.T) {
	r := fieldcfg.Requirements{Service: reqSvc()}
	from := uuid.New()
	ch := &gates.Change{Workspace: ws, TeamID: team, IssueTypeID: typ, From: &from, To: done,
		After: state("builtin:title", `"t"`, "builtin:status", `"s"`, "builtin:issue_type", `"i"`, "custom:alw", `"x"`)}
	got, err := r.Missing(bg, nil, ch)
	if err != nil || !sameSet(fieldsOf(got), []string{"custom:trn", "custom:sid"}) {
		t.Fatalf("%v %v", got, err)
	}
	ch.From = &done
	if got, _ = r.Missing(bg, nil, ch); len(got) != 0 {
		t.Fatalf("same status is not a transition: %v", got)
	}
	ch.Create, ch.From = true, nil
	if got, _ = r.Missing(bg, nil, ch); len(got) != 3 {
		t.Fatalf("create: %v", got)
	}
}

// Adapter-level: gates.Change.Before decides whether an always field was cleared by this write.
func TestRequirementsAdapterLegacyEmpty(t *testing.T) {
	r := fieldcfg.Requirements{Service: reqSvc()}
	base := []string{"builtin:title", `"t"`, "builtin:status", `"s"`, "builtin:issue_type", `"i"`}
	from := uuid.New()
	mk := func(before, after map[string]json.RawMessage, create bool) *gates.Change {
		ch := &gates.Change{Workspace: ws, TeamID: team, IssueTypeID: typ, From: &from, To: from, Create: create, After: after}
		if before != nil {
			ch.Before = before
		}
		return ch
	}
	legacy := state(base...)
	set := state(append(append([]string{}, base...), "custom:alw", `"x"`)...)
	cleared := state(append(append([]string{}, base...), "custom:alw", `""`)...)
	cases := map[string]struct {
		ch   *gates.Change
		want []string
	}{
		"unrelated update of a legacy empty field passes": {mk(legacy, legacy, false), nil},
		"patch clearing the field fails":                  {mk(set, cleared, false), []string{"custom:alw"}},
		"patch clearing to null fails":                    {mk(set, legacy, false), []string{"custom:alw"}},
		"patch explicitly setting empty on legacy fails":  {mk(legacy, cleared, false), []string{"custom:alw"}},
		"unknown Before stays strict":                     {mk(nil, legacy, false), []string{"custom:alw"}},
		"create still enforces":                           {mk(nil, legacy, true), []string{"custom:onc", "custom:alw"}},
	}
	for name, c := range cases {
		got, err := r.Missing(bg, nil, c.ch)
		if err != nil || !sameSet(fieldsOf(got), c.want) {
			t.Errorf("%s: %v %v", name, got, err)
		}
	}
	// on_transition is unchanged by Before: entering a matching status still requires the value.
	to := done
	tr := mk(legacy, legacy, false)
	tr.To = to
	if got, _ := r.Missing(bg, nil, tr); !sameSet(fieldsOf(got), []string{"custom:trn", "custom:sid"}) {
		t.Errorf("transition: %v", got)
	}
}
