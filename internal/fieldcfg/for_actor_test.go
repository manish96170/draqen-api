package fieldcfg_test

import (
	"testing"

	"github.com/google/uuid"

	"github.com/manish96170/draqen-api/internal/fieldcfg"
)

func all(string) bool { return true }

func actorFields(t *testing.T, rows []fieldcfg.Row, a fieldcfg.ActorView, iss *fieldcfg.IssueView) map[string]fieldcfg.ResolvedField {
	t.Helper()
	s := svc(rows, fieldcfg.CustomDef{Key: "env", Type: "select"}, fieldcfg.CustomDef{Key: "old", Type: "text", Archived: true})
	out, err := s.ForActor(bg, eff(t, s), a, iss)
	if err != nil {
		t.Fatal(err)
	}
	m := map[string]fieldcfg.ResolvedField{}
	for _, f := range out {
		m[f.Field] = f
	}
	return m
}

func TestForActorStaff(t *testing.T) {
	role := uuid.New()
	rows := []fieldcfg.Row{
		{Field: "custom:env", IsVisible: bp(true), LabelI18n: map[string]string{"en": "Environment", "es": "Entorno"}, RequiredMode: sp("on_transition"), RequiredStatusCategories: []string{"completed"}},
		{Field: "custom:old", IsVisible: bp(true)},
		{Field: "builtin:priority", RequiredMode: sp("always"), EditMode: sp("restricted"), EditableBy: &fieldcfg.EditableBy{RoleIDs: []uuid.UUID{role}}},
		{Field: "builtin:labels", IsVisible: bp(false)},
		{Field: "builtin:assignees", RequiredMode: sp("on_create")},
	}
	a := fieldcfg.ActorView{CanView: func(k string) bool { return k != "components" }, CanEdit: all, Langs: []string{"es"}}
	m := actorFields(t, rows, a, nil)
	if _, ok := m["builtin:labels"]; ok {
		t.Error("hidden field listed")
	}
	if _, ok := m["builtin:components"]; ok {
		t.Error("field without view atom listed")
	}
	if _, ok := m["custom:old"]; ok {
		t.Error("archived field listed")
	}
	if env := m["custom:env"]; env.Label != "Entorno" || env.RequiredOnCreate || env.RequiredOnTransition.Categories[0] != "completed" {
		t.Errorf("env %+v", env)
	}
	if p := m["builtin:priority"]; p.Editable || !p.RequiredAlways || !p.RequiredOnCreate {
		t.Errorf("restricted edit without role: %+v", p)
	}
	if as := m["builtin:assignees"]; !as.RequiredOnCreate || as.RequiredAlways || !as.Editable {
		t.Errorf("assignees %+v", as)
	}
	a.RoleIDs = []uuid.UUID{role}
	if !actorFields(t, rows, a, nil)["builtin:priority"].Editable {
		t.Error("role holder must edit")
	}
	a.IncludeArchived, a.CanEdit = true, func(k string) bool { return k != "priority" }
	m = actorFields(t, rows, a, nil)
	if old, ok := m["custom:old"]; !ok || old.Editable {
		t.Errorf("archived read-only: %+v", old)
	}
	if m["builtin:priority"].Editable {
		t.Error("edit atom denied")
	}
}

// RULE-54 matrix: customer_editable x status category x customer_visible.
func TestForActorCustomer(t *testing.T) {
	rows := []fieldcfg.Row{
		{Field: "builtin:priority", CustomerVisible: bp(true), CustomerEditable: sp("until_triaged")},
		{Field: "builtin:priority", Team: &team, IssueType: &typ, CustomerEditable: sp("until_triaged")},
	}
	a := fieldcfg.ActorView{Customer: true, CanView: all, CanEdit: all}
	for cat, want := range map[string]bool{"triage": true, "backlog": true, "unstarted": true, "started": false, "completed": false, "canceled": false} {
		got := actorFields(t, rows, a, &fieldcfg.IssueView{StatusCategory: cat})["builtin:priority"]
		if got.Editable != want {
			t.Errorf("until_triaged in %s = %v", cat, got.Editable)
		}
	}
	if !actorFields(t, rows, a, nil)["builtin:priority"].Editable {
		t.Error("create is untriaged")
	}
	m := actorFields(t, rows, a, nil)
	if _, ok := m["builtin:assignees"]; !ok {
		t.Error("customer visible by default registry")
	}
	if _, ok := m["builtin:labels"]; ok {
		t.Error("customer must not see non-customer field")
	}
	if m["builtin:status"].Editable {
		t.Error("customer_editable never")
	}
	rows[0].CustomerEditable = sp("always")
	if got := actorFields(t, rows[:1], a, &fieldcfg.IssueView{StatusCategory: "completed"})["builtin:priority"]; !got.Editable {
		t.Error("always")
	}
	rows[0].CustomerEditable = sp("never")
	if got := actorFields(t, rows[:1], a, nil)["builtin:priority"]; got.Editable {
		t.Error("never")
	}
}
