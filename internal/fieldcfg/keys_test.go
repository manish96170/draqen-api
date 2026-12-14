package fieldcfg_test

import (
	"reflect"
	"testing"

	"github.com/manish96170/draqen-api/internal/fieldcfg"
)

func TestNormalizeKey(t *testing.T) {
	cases := map[string]string{
		"title": "builtin:title", "builtin:title": "builtin:title", "status_id": "builtin:status", "assignee": "builtin:assignees",
		"assignee_id": "builtin:assignees", "assignee_ids": "builtin:assignees", "add_assignee_ids": "builtin:assignees",
		"remove_label_ids": "builtin:labels", "parent_id": "builtin:parent", "estimate_points": "builtin:estimate",
		"custom.env": "custom:env", "custom:env": "custom:env", "custom_fields.env": "custom:env", " custom.env ": "custom:env",
	}
	for in, want := range cases {
		if got, ok := fieldcfg.NormalizeKey(in); !ok || got != want {
			t.Errorf("%q = %q %v, want %q", in, got, ok, want)
		}
	}
	for _, in := range []string{"expected_version", "gate_override", "builtin:nope", "custom.", "custom:", "", "nope"} {
		if got, ok := fieldcfg.NormalizeKey(in); ok {
			t.Errorf("%q must not be a field, got %q", in, got)
		}
	}
	if fieldcfg.CanonicalKey(fieldcfg.KindBuiltin, "title") != "builtin:title" || fieldcfg.CanonicalKey(fieldcfg.KindCustom, "x") != "custom:x" {
		t.Error("CanonicalKey")
	}
}

func TestNormalizeKeysNilStaysUnknown(t *testing.T) {
	if fieldcfg.NormalizeKeys(nil) != nil {
		t.Fatal("nil must stay nil")
	}
	if got := fieldcfg.NormalizeKeys([]string{"expected_version"}); got == nil || len(got) != 0 {
		t.Fatalf("non-field only must be a non-nil empty set: %#v", got)
	}
	got := fieldcfg.NormalizeKeys([]string{"custom.b", "assignee_ids", "add_assignee_ids", "custom:a"})
	if !reflect.DeepEqual(got, []string{"builtin:assignees", "custom:a", "custom:b"}) {
		t.Fatalf("%v", got)
	}
}
