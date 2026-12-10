package schemas

import (
	"os"
	"strings"
	"testing"

	"github.com/santhosh-tekuri/jsonschema/v6"
)

func compile(t *testing.T) *jsonschema.Schema {
	t.Helper()
	raw, err := os.ReadFile("security_policy_identity.v1.json")
	if err != nil {
		t.Fatal(err)
	}
	doc, err := jsonschema.UnmarshalJSON(strings.NewReader(string(raw)))
	if err != nil {
		t.Fatal(err)
	}
	c := jsonschema.NewCompiler()
	if err := c.AddResource("security_policy_identity.v1.json", doc); err != nil {
		t.Fatal(err)
	}
	s, err := c.Compile("security_policy_identity.v1.json")
	if err != nil {
		t.Fatal(err)
	}
	return s
}

func TestSecurityPolicyIdentityKeys(t *testing.T) {
	s := compile(t)
	for _, c := range []struct {
		name, doc string
		ok        bool
	}{
		{"documented defaults", `{"customer_admin_policy": {"can_invite": true, "can_grant_admin": false, "max_pending_invites": 50, "max_invites_per_day": 100, "max_members": null, "can_approve_domain_joins": true}, "bulk_invite": {"max_rows": 500}}`, true},
		{"empty policy", `{}`, true},
		{"cap on members", `{"customer_admin_policy": {"max_members": 25}}`, true},
		{"keys of the base schema are not rejected here", `{"v": 1, "session_max_age_s": 60}`, true},
		{"unknown key in customer_admin_policy", `{"customer_admin_policy": {"can_delete_everything": true}}`, false},
		{"can_grant_admin not a boolean", `{"customer_admin_policy": {"can_grant_admin": "yes"}}`, false},
		{"negative invite cap", `{"customer_admin_policy": {"max_pending_invites": -1}}`, false},
		{"zero member cap", `{"customer_admin_policy": {"max_members": 0}}`, false},
		{"bulk rows above 500", `{"bulk_invite": {"max_rows": 501}}`, false},
		{"bulk rows zero", `{"bulk_invite": {"max_rows": 0}}`, false},
		{"unknown key in bulk_invite", `{"bulk_invite": {"max_rows": 10, "dry": true}}`, false},
		{"bulk_invite not an object", `{"bulk_invite": 500}`, false},
	} {
		inst, err := jsonschema.UnmarshalJSON(strings.NewReader(c.doc))
		if err != nil {
			t.Fatal(err)
		}
		if err := s.Validate(inst); (err == nil) != c.ok {
			t.Errorf("%s: valid = %v, want %v (%v)", c.name, err == nil, c.ok, err)
		}
	}
}
