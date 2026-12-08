//go:build dbtest

package audit_test

import (
	"context"
	"testing"
)

// Only draqen_app may call the writer; no runtime role may INSERT into audit_payloads or audit_log directly, and the function is a pinned definer.
func TestPayloadWriterRoleGrants(t *testing.T) {
	r := newRig(t)
	ctx := context.Background()
	const fn = `audit.write(text, text, text, text, uuid, jsonb, uuid, text, text, inet, text, jsonb, jsonb)`
	for role, want := range map[string]bool{"draqen_app": true, "draqen_definer": true, "draqen_system": false, "draqen_worker": false, "draqen_authn": false,
		"draqen_public": false, "draqen_reporting": false, "draqen_retention": false, "public": false} {
		var has bool
		if err := r.e.admin.QueryRow(ctx, `SELECT CASE WHEN $1 = 'public' THEN has_function_privilege(0::oid, $2::regprocedure, 'EXECUTE') ELSE
			(CASE WHEN EXISTS (SELECT 1 FROM pg_roles WHERE rolname = $1) THEN has_function_privilege($1, $2::regprocedure, 'EXECUTE') ELSE false END) END`, role, fn).Scan(&has); err != nil {
			t.Fatal(err)
		}
		if has != want {
			t.Errorf("%s EXECUTE on the payload writer: %v, want %v", role, has, want)
		}
	}
	var def bool
	var owner, cfg string
	if err := r.e.admin.QueryRow(ctx, `SELECT prosecdef, pg_get_userbyid(proowner), array_to_string(proconfig, ',') FROM pg_proc WHERE oid = $1::regprocedure`, fn).Scan(&def, &owner, &cfg); err != nil {
		t.Fatal(err)
	}
	if !def || owner != "draqen_definer" || cfg != "search_path=pg_catalog, audit" {
		t.Errorf("writer: definer %v owner %s config %s", def, owner, cfg)
	}
	for _, q := range []string{`INSERT INTO audit_payloads (id, workspace_id, actor_label) VALUES (gen_random_uuid(), gen_random_uuid(), 'forged')`,
		`INSERT INTO audit_log (id, workspace_id, payload_hash, actor_type, action, category) VALUES (gen_random_uuid(), gen_random_uuid(), '\x00', 'user', 'a.b', 'config')`,
		`UPDATE audit_payloads SET actor_label = 'x'`, `DELETE FROM audit_payloads`} {
		if _, err := r.e.app.Exec(ctx, q); state(err) != "42501" {
			t.Errorf("draqen_app %q: %v", q, err)
		}
	}
}
