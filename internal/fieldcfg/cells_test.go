package fieldcfg_test

import (
	"testing"

	"github.com/google/uuid"

	"github.com/manish96170/draqen-api/internal/fieldcfg"
	"github.com/manish96170/draqen-api/internal/platform/apperr"
)

var (
	teamA = uuid.MustParse("00000000-0000-7000-8000-0000000000a1")
	typeA = uuid.MustParse("00000000-0000-7000-8000-0000000000b1")
	stat1 = uuid.MustParse("00000000-0000-7000-8000-0000000000c1")
)

func cenv() fieldcfg.CellEnv {
	return fieldcfg.CellEnv{Custom: map[string]fieldcfg.CustomDef{"env": {Key: "env", Type: "text"}, "old": {Key: "old", Type: "text", Archived: true}}}
}

func apply(t *testing.T, doc fieldcfg.Doc, sc fieldcfg.ScopeRef, cells ...fieldcfg.CellPatch) (fieldcfg.Doc, error) {
	t.Helper()
	return fieldcfg.ApplyCells(doc, sc, cells, cenv())
}

func code(t *testing.T, err error) string {
	t.Helper()
	var ae *apperr.Error
	if err == nil || !errorsAs(err, &ae) || len(ae.Fields) == 0 {
		t.Fatalf("want a validation error, got %v", err)
	}
	if ae.Status != 422 {
		t.Fatalf("status %d, want 422", ae.Status)
	}
	return ae.Fields[0].Code + "@" + ae.Fields[0].Path
}

func TestScopeCheck(t *testing.T) {
	ws := fieldcfg.ScopeRef{Scope: "workspace"}
	for name, sc := range map[string]fieldcfg.ScopeRef{
		"team without id":       {Scope: "team"},
		"workspace with team":   {Scope: "workspace", Team: &teamA},
		"issue_type with team":  {Scope: "issue_type", Team: &teamA, IssueType: &typeA},
		"team_type without typ": {Scope: "team_type", Team: &teamA},
		"unknown":               {Scope: "project"},
	} {
		if err := sc.Check(); err == nil {
			t.Errorf("%s accepted", name)
		}
	}
	if ws.Check() != nil || (fieldcfg.ScopeRef{Scope: "team_type", Team: &teamA, IssueType: &typeA}).Check() != nil {
		t.Fatal("valid scopes refused")
	}
}

func TestSetWritesOnlyTheScopeLayer(t *testing.T) {
	sc := fieldcfg.ScopeRef{Scope: "team", Team: &teamA}
	d, err := apply(t, fieldcfg.Doc{V: 1}, sc, fieldcfg.CellPatch{Field: "custom:env", Set: map[string]any{"is_visible": true, "required_mode": "always"}})
	if err != nil {
		t.Fatal(err)
	}
	if len(d.FieldConfigs) != 1 || d.FieldConfigs[0].Team == nil || *d.FieldConfigs[0].Team != teamA || d.FieldConfigs[0].IssueType != nil {
		t.Fatalf("row: %+v", d.FieldConfigs)
	}
	if *d.FieldConfigs[0].RequiredMode != "always" || !*d.FieldConfigs[0].IsVisible {
		t.Fatal("attributes lost")
	}
}

func TestResetDeletesRowAndUnsetDropsEmptyRow(t *testing.T) {
	sc := fieldcfg.ScopeRef{Scope: "workspace"}
	d, _ := apply(t, fieldcfg.Doc{V: 1}, sc, fieldcfg.CellPatch{Field: "custom:env", Set: map[string]any{"is_visible": true}})
	d2, err := apply(t, d, sc, fieldcfg.CellPatch{Field: "custom:env", Reset: true})
	if err != nil || len(d2.FieldConfigs) != 0 {
		t.Fatalf("reset: %v %+v", err, d2.FieldConfigs)
	}
	d3, err := apply(t, d, sc, fieldcfg.CellPatch{Field: "custom:env", Unset: []string{"is_visible"}})
	if err != nil || len(d3.FieldConfigs) != 0 {
		t.Fatalf("unset: %v %+v", err, d3.FieldConfigs)
	}
	if len(d.FieldConfigs) != 1 {
		t.Fatal("input modified")
	}
	// a reset at team scope leaves the workspace row alone
	both, _ := apply(t, d, fieldcfg.ScopeRef{Scope: "team", Team: &teamA}, fieldcfg.CellPatch{Field: "custom:env", Set: map[string]any{"is_visible": false}})
	after, _ := apply(t, both, fieldcfg.ScopeRef{Scope: "team", Team: &teamA}, fieldcfg.CellPatch{Field: "custom:env", Reset: true})
	if len(after.FieldConfigs) != 1 || after.FieldConfigs[0].Team != nil {
		t.Fatalf("team reset touched another layer: %+v", after.FieldConfigs)
	}
}
