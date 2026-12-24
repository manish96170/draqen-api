package fieldshttp_test

import (
	"testing"
)

// Each write asks on replay exactly the atoms its service asks before the write.
func TestReplayAuthorizeAsksTheHandlerAtoms(t *testing.T) {
	cases := []struct {
		method, path, body string
		atoms              []string
	}{
		{"POST", "/v1/fields", `{"key":"env","type":"text","name_i18n":{"en":"E"}}`, []string{"field.definition.manage"}},
		{"POST", "/v1/fields", `{"key":"env","type":"text","name_i18n":{"en":"E"},"is_role_field":true}`, []string{"field.definition.manage", "role_field.manage"}},
		{"PATCH", "/v1/fields/018f3a52-6c1d-7b2e-9a40-3d5f7e1c2b91", `{"expected_version":1}`, []string{"field.definition.manage"}},
		{"POST", "/v1/fields/018f3a52-6c1d-7b2e-9a40-3d5f7e1c2b91/archive", ``, []string{"field.definition.manage"}},
		{"POST", "/v1/fields/018f3a52-6c1d-7b2e-9a40-3d5f7e1c2b91/restore", ``, []string{"field.definition.manage"}},
		{"PUT", "/v1/field-configs", `{"scope":{"scope":"workspace"},"cells":[]}`, []string{"field.config.edit"}},
		{"POST", "/v1/field-configs/publish", `{"expected_draft_version":1}`, []string{"field.config.publish"}},
		{"POST", "/v1/field-configs/versions/1/restore", ``, []string{"config.version.restore", "field.config.publish"}},
	}
	for _, c := range cases {
		r := newReplayRig(t)
		if first := r.do(t, r.alice, c.method, c.path, "k", c.body); first.Status != 200 {
			t.Fatalf("%s %s: first %d %s", c.method, c.path, first.Status, first.Body)
		}
		r.g.take()
		if again := r.do(t, r.alice, c.method, c.path, "k", c.body); again.Status != 200 {
			t.Fatalf("%s %s: replay %d", c.method, c.path, again.Status)
		}
		got := r.g.take()
		if len(got) != len(c.atoms) {
			t.Fatalf("%s %s: replay asked %v, want %v", c.method, c.path, got, c.atoms)
		}
		for i := range got {
			if got[i] != c.atoms[i] {
				t.Fatalf("%s %s: replay asked %v, want %v", c.method, c.path, got, c.atoms)
			}
		}
	}
}
