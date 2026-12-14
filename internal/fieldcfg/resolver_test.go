package fieldcfg_test

import (
	"context"
	"testing"

	"github.com/google/uuid"

	"github.com/manish96170/draqen-api/internal/fieldcfg"
)

var (
	bg = context.Background()
	ws = uuid.MustParse("00000000-0000-4000-8000-0000000000f1")
)

func eff(t *testing.T, s *fieldcfg.Service) *fieldcfg.Effective {
	t.Helper()
	e, err := s.Effective(bg, nil, ws, team, &typ)
	if err != nil {
		t.Fatal(err)
	}
	return e
}

func TestEffectiveRegistryAndCustom(t *testing.T) {
	e := eff(t, svc(nil, fieldcfg.CustomDef{Key: "env", Type: "select"}, fieldcfg.CustomDef{Key: "old", Type: "text", Archived: true}))
	if len(e.Items) != len(fieldcfg.Registry())+2 {
		t.Fatalf("%d items", len(e.Items))
	}
	title, _ := e.Item("builtin:title")
	if !title.IsVisible || title.RequiredMode != "always" || !title.CustomerVisible || title.CustomerEditable != "until_triaged" {
		t.Fatalf("%+v", title)
	}
	env, _ := e.Item("custom:env")
	if env.IsVisible || env.RequiredMode != "never" || env.GroupKey == nil || *env.GroupKey != "custom" {
		t.Fatalf("%+v", env)
	}
	if old, _ := e.Item("custom:old"); !old.Archived {
		t.Fatal("archived flag lost")
	}
	if _, ok := e.Item("custom:nope"); ok {
		t.Fatal("unknown field found")
	}
}

func TestEffectiveOrderAndETag(t *testing.T) {
	rows := []fieldcfg.Row{{Field: "builtin:priority", IsVisible: bp(true), SortKey: sp("0")}}
	a, b := eff(t, svc(rows)), eff(t, svc(rows))
	if a.ETag != b.ETag || a.ETag == "" {
		t.Fatal("etag not stable")
	}
	if a.Items[0].Field != "builtin:priority" {
		t.Fatalf("first = %s (people group, lowest sort_key)", a.Items[0].Field)
	}
	rows[0].RequiredMode = sp("on_create")
	if eff(t, svc(rows)).ETag == a.ETag {
		t.Fatal("etag must change with content")
	}
	lastGroups := a.Items[len(a.Items)-1]
	if lastGroups.GroupKey != nil && *lastGroups.GroupKey != "customer" && *lastGroups.GroupKey != "custom" {
		t.Fatalf("last %+v", lastGroups.GroupKey)
	}
}

func TestEffectiveIgnoresForeignLayers(t *testing.T) {
	other := uuid.MustParse("00000000-0000-4000-8000-0000000000a9")
	rows := []fieldcfg.Row{
		{Field: "builtin:priority", Team: &other, RequiredMode: sp("always")},
		{Field: "builtin:priority", IssueType: &other, RequiredMode: sp("always")},
		{Field: "builtin:ghost", IsVisible: bp(true)},
	}
	e := eff(t, svc(rows))
	if p, _ := e.Item("builtin:priority"); p.RequiredMode != "never" {
		t.Fatal("foreign layer applied")
	}
	if _, ok := e.Item("builtin:ghost"); ok {
		t.Fatal("unknown field row created a field")
	}
}

// RULE-44 clamps, one case per rule.
func TestFixedFieldsAndFlags(t *testing.T) {
	rows := []fieldcfg.Row{
		{Field: "builtin:title", IsVisible: bp(false), RequiredMode: sp("never")},
		{Field: "builtin:status", IsVisible: bp(false), RequiredMode: sp("on_create")},
		{Field: "builtin:reporter", RequiredMode: sp("always")},
		{Field: "builtin:labels", CustomerVisible: bp(true), CustomerEditable: sp("always")},
		{Field: "builtin:priority", IsVisible: bp(false), RequiredMode: sp("always")},
	}
	e := eff(t, svc(rows))
	get := func(f string) fieldcfg.Resolved { r, _ := e.Item(f); return r }
	if r := get("builtin:title"); !r.IsVisible || r.RequiredMode != "always" {
		t.Errorf("title %+v", r)
	}
	if r := get("builtin:status"); !r.IsVisible || r.RequiredMode != "always" {
		t.Errorf("status %+v", r)
	}
	if r := get("builtin:reporter"); r.RequiredMode != "never" {
		t.Errorf("req:no field required: %+v", r)
	}
	if r := get("builtin:labels"); r.CustomerVisible || r.CustomerEditable != "never" {
		t.Errorf("cust:no field customer attrs: %+v", r)
	}
	if r := get("builtin:priority"); r.IsVisible || r.RequiredMode != "always" {
		t.Errorf("hideable and requirable field must follow the row: %+v", r)
	}
	for _, k := range []string{"estimate", "attachments"} {
		if r := get("builtin:" + k); r.Key != k {
			t.Errorf("registry %s", k)
		}
	}
}

func TestRegistryComplete(t *testing.T) {
	seen := map[string]bool{}
	for i, b := range fieldcfg.Registry() {
		if seen[b.Key] || b.Type == "" || b.Required == "" {
			t.Errorf("entry %d %s", i, b.Key)
		}
		seen[b.Key] = true
		if d := fieldcfg.BuiltinDefault(i); d.Field != "builtin:"+b.Key || d.RequiredMode != b.Required {
			t.Errorf("default %s", b.Key)
		}
	}
	for _, k := range []string{"title", "status", "issue_type"} {
		for _, b := range fieldcfg.Registry() {
			if b.Key == k && (!b.Fixed || b.Hide) {
				t.Errorf("%s must be fixed", k)
			}
		}
	}
}
