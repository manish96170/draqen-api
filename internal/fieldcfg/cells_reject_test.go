package fieldcfg_test

import (
	"encoding/json"
	"strings"
	"testing"

	"github.com/manish96170/draqen-api/internal/fieldcfg"
)

func TestCellRejections(t *testing.T) {
	sc := fieldcfg.ScopeRef{Scope: "workspace"}
	long := strings.Repeat("x", 600)
	cases := map[string]struct {
		c    fieldcfg.CellPatch
		want string
	}{
		"unknown builtin":      {fieldcfg.CellPatch{Field: "builtin:nope", Set: map[string]any{"is_visible": true}}, "unknown_reference@/cells/0/field"},
		"unknown custom":       {fieldcfg.CellPatch{Field: "custom:zzz", Set: map[string]any{"is_visible": true}}, "unknown_reference@/cells/0/field"},
		"archived custom":      {fieldcfg.CellPatch{Field: "custom:old", Set: map[string]any{"is_visible": true}}, "invalid@/cells/0/field"},
		"bad ref":              {fieldcfg.CellPatch{Field: "env", Set: map[string]any{"is_visible": true}}, "invalid@/cells/0/field"},
		"empty":                {fieldcfg.CellPatch{Field: "custom:env"}, "required@/cells/0"},
		"reset with set":       {fieldcfg.CellPatch{Field: "custom:env", Reset: true, Set: map[string]any{"is_visible": true}}, "invalid@/cells/0"},
		"unknown attr":         {fieldcfg.CellPatch{Field: "custom:env", Set: map[string]any{"colour": 1}}, "invalid_enum@/cells/0/set/colour"},
		"unknown unset":        {fieldcfg.CellPatch{Field: "custom:env", Unset: []string{"colour"}}, "invalid_enum@/cells/0/unset/0"},
		"bool type":            {fieldcfg.CellPatch{Field: "custom:env", Set: map[string]any{"is_visible": "yes"}}, "invalid_type@/cells/0/set/is_visible"},
		"mode enum":            {fieldcfg.CellPatch{Field: "custom:env", Set: map[string]any{"required_mode": "sometimes"}}, "invalid_enum@/cells/0/set/required_mode"},
		"on_transition empty":  {fieldcfg.CellPatch{Field: "custom:env", Set: map[string]any{"required_mode": "on_transition"}}, "required@/cells/0/set/required_mode"},
		"targets without mode": {fieldcfg.CellPatch{Field: "custom:env", Set: map[string]any{"required_status_ids": []string{stat1.String()}}}, "invalid@/cells/0/set/required_status_ids"},
		"targets wrong mode":   {fieldcfg.CellPatch{Field: "custom:env", Set: map[string]any{"required_mode": "always", "required_status_categories": []string{"started"}}}, "invalid@/cells/0/set/required_mode"},
		"bad category":         {fieldcfg.CellPatch{Field: "custom:env", Set: map[string]any{"required_mode": "on_transition", "required_status_categories": []string{"doing"}}}, "invalid_enum@/cells/0/set/required_mode/required_status_categories"},
		"restricted no by":     {fieldcfg.CellPatch{Field: "custom:env", Set: map[string]any{"edit_mode": "restricted"}}, "required@/cells/0/set/edit_mode"},
		"anyone with by":       {fieldcfg.CellPatch{Field: "custom:env", Set: map[string]any{"edit_mode": "anyone", "editable_by": map[string]any{"role_ids": []string{}, "group_ids": []string{}}}}, "invalid@/cells/0/set/edit_mode"},
		"static no value":      {fieldcfg.CellPatch{Field: "custom:env", Set: map[string]any{"default_kind": "static"}}, "required@/cells/0/set/default_kind"},
		"value not static":     {fieldcfg.CellPatch{Field: "custom:env", Set: map[string]any{"default_kind": "none", "default_value": "x"}}, "invalid@/cells/0/set/default_kind"},
		"value alone":          {fieldcfg.CellPatch{Field: "custom:env", Set: map[string]any{"default_value": "x"}}, "invalid@/cells/0/set/default_value"},
		"group enum":           {fieldcfg.CellPatch{Field: "custom:env", Set: map[string]any{"group_key": "misc"}}, "invalid_enum@/cells/0/set/group_key"},
		"label too long":       {fieldcfg.CellPatch{Field: "custom:env", Set: map[string]any{"label_i18n": map[string]string{"en": long}}}, "too_long@/cells/0/set/label_i18n"},
		"placement key":        {fieldcfg.CellPatch{Field: "custom:env", Set: map[string]any{"placement": map[string]bool{"popup": true}}}, "invalid_enum@/cells/0/set/placement"},
		"customer enum":        {fieldcfg.CellPatch{Field: "custom:env", Set: map[string]any{"customer_editable": "sometimes"}}, "invalid_enum@/cells/0/set/customer_editable"},
	}
	for name, c := range cases {
		_, err := apply(t, fieldcfg.Doc{V: 1}, sc, c.c)
		if got := code(t, err); got != c.want {
			t.Errorf("%s: %s, want %s", name, got, c.want)
		}
	}
	if _, err := fieldcfg.ApplyCells(fieldcfg.Doc{V: 1}, sc, nil, cenv()); err == nil {
		t.Error("empty patch accepted")
	}
	dup := []fieldcfg.CellPatch{{Field: "custom:env", Reset: true}, {Field: "custom:env", Reset: true}}
	if _, err := fieldcfg.ApplyCells(fieldcfg.Doc{V: 1}, sc, dup, cenv()); err == nil {
		t.Error("duplicate field accepted")
	}
	many := make([]fieldcfg.CellPatch, fieldcfg.MaxCells+1)
	if _, err := fieldcfg.ApplyCells(fieldcfg.Doc{V: 1}, sc, many, cenv()); err == nil {
		t.Error("oversized patch accepted")
	}
}

func TestOnTransitionUnitReplacesTargets(t *testing.T) {
	sc := fieldcfg.ScopeRef{Scope: "workspace"}
	d, err := apply(t, fieldcfg.Doc{V: 1}, sc, fieldcfg.CellPatch{Field: "custom:env", Set: map[string]any{"required_mode": "on_transition", "required_status_ids": []string{stat1.String()}}})
	if err != nil {
		t.Fatal(err)
	}
	d, err = apply(t, d, sc, fieldcfg.CellPatch{Field: "custom:env", Set: map[string]any{"required_mode": "always"}})
	if err != nil || len(d.FieldConfigs[0].RequiredStatusIDs) != 0 {
		t.Fatalf("targets kept: %v %+v", err, d.FieldConfigs)
	}
}

func TestDocRoundTrip(t *testing.T) {
	sc := fieldcfg.ScopeRef{Scope: "team_type", Team: &teamA, IssueType: &typeA}
	d, _ := apply(t, fieldcfg.Doc{V: 1}, sc, fieldcfg.CellPatch{Field: "custom:env", Set: map[string]any{"is_visible": true}})
	raw, err := fieldcfg.EncodeDoc(d)
	if err != nil {
		t.Fatal(err)
	}
	back, err := fieldcfg.DecodeDoc(raw)
	if err != nil || len(back.FieldConfigs) != 1 {
		t.Fatalf("%v %s", err, raw)
	}
	for _, bad := range []string{`{"v":2,"field_configs":[],"backfills":[]}`, `{"v":1,"field_configs":[],"backfills":[{}]}`, `{"v":1,"x":1}`,
		`{"v":1,"field_configs":[{"field":"custom:a"},{"field":"custom:a"}],"backfills":[]}`} {
		if _, err := fieldcfg.DecodeDoc([]byte(bad)); err == nil {
			t.Errorf("accepted %s", bad)
		}
	}
	var m map[string]any
	_ = json.Unmarshal(raw, &m)
}
