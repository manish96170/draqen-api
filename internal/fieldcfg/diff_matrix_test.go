package fieldcfg_test

import (
	"encoding/json"
	"testing"

	"github.com/google/uuid"

	"github.com/manish96170/draqen-api/internal/fieldcfg"
)

func TestStaticDefaultUsesTypeCheck(t *testing.T) {
	rep := run(t, fieldcfg.Row{Field: "custom:env", DefaultKind: s("static"), DefaultValue: json.RawMessage(`"bad"`)})
	if !has(rep.Errors, "invalid_type") {
		t.Fatalf("%+v", rep)
	}
	if rep := run(t, fieldcfg.Row{Field: "builtin:priority", DefaultKind: s("static"), DefaultValue: json.RawMessage(`"x"`)}); rep.OK() {
		t.Fatal("a static default of a built-in is refused")
	}
}

func TestReferencesMustExist(t *testing.T) {
	other := uuid.New()
	rep := run(t, fieldcfg.Row{Field: "custom:env", Team: &other}, fieldcfg.Row{Field: "custom:env", IssueType: &other},
		fieldcfg.Row{Field: "custom:old", IsVisible: b(true)}, fieldcfg.Row{Field: "custom:ghost", IsVisible: b(true)},
		fieldcfg.Row{Field: "custom:pick", EditMode: s("restricted"), EditableBy: &fieldcfg.EditableBy{RoleIDs: []uuid.UUID{other}, GroupIDs: []uuid.UUID{other}}})
	if len(rep.Errors) < 6 {
		t.Fatalf("%d errors: %+v", len(rep.Errors), rep.Errors)
	}
}

func TestBuiltinRulesRULE44(t *testing.T) {
	for name, r := range map[string]fieldcfg.Row{
		"hide fixed":     {Field: "builtin:title", IsVisible: b(false)},
		"lower fixed":    {Field: "builtin:title", RequiredMode: s("never")},
		"require req:no": {Field: "builtin:labels", RequiredMode: s("always")},
		"hide a hide:no": {Field: "builtin:estimate", IsVisible: b(false)},
	} {
		if rep := run(t, r); rep.OK() && name != "hide a hide:no" {
			t.Errorf("%s accepted", name)
		}
	}
	if rep := run(t, fieldcfg.Row{Field: "builtin:priority", IsVisible: b(false), RequiredMode: s("always")}); !rep.OK() {
		t.Fatalf("legal row refused: %+v", rep)
	}
}

func TestDiffAndPlan(t *testing.T) {
	live := []fieldcfg.LiveRow{
		{ID: uuid.New(), Version: 2, Row: fieldcfg.Row{Field: "custom:env", IsVisible: b(true)}},
		{ID: uuid.New(), Version: 1, Row: fieldcfg.Row{Field: "custom:who", Team: &teamA, IsVisible: b(true)}},
		{ID: uuid.New(), Version: 1, Row: fieldcfg.Row{Field: "custom:pick", IsVisible: b(true)}},
	}
	next := fieldcfg.Doc{V: 1, FieldConfigs: []fieldcfg.Row{
		{Field: "custom:env", IsVisible: b(false)},      // update
		{Field: "custom:pick", IsVisible: b(true)},      // same
		{Field: "builtin:priority", IsVisible: b(true)}, // insert
		{Field: "builtin:estimate"},                     // empty: ignored
	}}
	p := fieldcfg.Diff(live, next, uuid.New)
	if len(p.Insert) != 1 || len(p.Update) != 1 || len(p.Delete) != 1 || p.Update[0].Version != 2 {
		t.Fatalf("%+v", p)
	}
	if !fieldcfg.Diff(live, fieldcfg.LiveDoc(live), uuid.New).Empty() {
		t.Fatal("identical documents differ")
	}
}

func TestMatrixSourceOwnAndDirty(t *testing.T) {
	live := fieldcfg.Doc{V: 1, FieldConfigs: []fieldcfg.Row{{Field: "custom:env", IsVisible: b(true), RequiredMode: s("on_create")}}}
	draft := fieldcfg.Doc{V: 1, FieldConfigs: append(append([]fieldcfg.Row{}, live.FieldConfigs...), fieldcfg.Row{Field: "custom:env", Team: &teamA, IsVisible: b(false)})}
	defs := []fieldcfg.DefInfo{{CustomDef: fieldcfg.CustomDef{ID: fid, Key: "env", Type: "text"}, NameI18n: map[string]string{"en": "Env"}}}
	rows := fieldcfg.BuildMatrix(live, &draft, defs, fieldcfg.ScopeRef{Scope: "team", Team: &teamA})
	var env fieldcfg.MatrixRow
	for _, r := range rows {
		if r.Field == "custom:env" {
			env = r
		}
	}
	vis, req := env.Cells["is_visible"], env.Cells["required"]
	if vis.Source != "team" || !vis.Own || !vis.Dirty || vis.Value != false {
		t.Fatalf("visible: %+v", vis)
	}
	if req.Source != "workspace" || req.Own || req.Dirty {
		t.Fatalf("required: %+v", req)
	}
	if env.Name != "Env" || len(rows) != len(fieldcfg.Registry())+1 {
		t.Fatalf("rows %d name %q", len(rows), env.Name)
	}
}
