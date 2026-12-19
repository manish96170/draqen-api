package filter

import "testing"

var defsFixture = []CustomFieldInfo{
	{Key: "score", Type: "number"}, {Key: "area", Type: "multiselect", Options: []string{"a", "b"}},
	{Key: "old", Type: "text", Archived: true}, {Key: "weird", Type: "nope"},
}

func keys(r RegistryResponse) map[string]Field {
	m := map[string]Field{}
	for _, f := range r.Fields {
		m[f.Key] = f
	}
	return m
}

func TestRegistryCustomFields(t *testing.T) {
	in := Ctx{MemberType: "internal"}
	r, _ := BuildRegistry(in, EntityIssue, defsFixture)
	k := keys(r)
	if k["custom_fields.score"].Type != TNumber || len(k["custom_fields.area"].Values) != 2 {
		t.Fatalf("custom entries missing: %v", k)
	}
	if _, bad := k["custom_fields.old"]; bad {
		t.Error("archived definition served")
	}
	if _, bad := k["custom_fields.weird"]; bad {
		t.Error("unknown type served")
	}
	if p, _ := BuildRegistry(in, EntityProject, defsFixture); keys(p)["custom_fields.score"].Key == "" {
		t.Error("projects have custom fields")
	}
	if c, _ := BuildRegistry(in, EntityCustomer, defsFixture); keys(c)["custom_fields.score"].Key != "" {
		t.Error("customers have no custom fields in v1")
	}
	for _, mt := range []string{"customer", "guest", ""} {
		r, _ := BuildRegistry(Ctx{MemberType: mt}, EntityIssue, defsFixture)
		for key := range keys(r) {
			if len(key) > 14 && key[:14] == CustomPrefix {
				t.Errorf("%q sees %s", mt, key)
			}
		}
	}
}

func TestRegistryWithoutViewableDefinitionsListsBuiltInsOnly(t *testing.T) {
	// A non-viewable definition is simply not returned by the port, so it cannot appear.
	r, _ := BuildRegistry(viewer, EntityIssue, nil)
	if len(r.Fields) != len(Registry(EntityIssue)) {
		t.Fatalf("%d fields", len(r.Fields))
	}
}

func TestETagDiffersWithCustomFields(t *testing.T) {
	a, _ := BuildRegistry(Ctx{MemberType: "internal"}, EntityIssue, nil)
	b, _ := BuildRegistry(Ctx{MemberType: "internal"}, EntityIssue, defsFixture)
	if ETag(a) == ETag(b) {
		t.Fatal("same ETag for different registries")
	}
}
