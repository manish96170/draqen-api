//go:build dbtest

package roles

import (
	"strings"
	"testing"
)

// F02-48: nothing but draqen_app (and the owner) holds a privilege on an identity table, column or function: the catalogue is read for every grantee, PUBLIC included, so a
// privilege the matrix rows do not name is found too.
func TestIdentityHasNoGrantOutsideTheMatrix(t *testing.T) {
	e := setup(t)
	tables := identityTables(t)
	rel := column(t, e, `SELECT c.relname || ' ' || coalesce(r.rolname, 'PUBLIC') || ' ' || x.privilege_type FROM pg_class c, aclexplode(c.relacl) x LEFT JOIN pg_roles r ON r.oid = x.grantee
	  WHERE c.relnamespace = 'public'::regnamespace AND c.relname = ANY($1) AND x.grantee <> c.relowner AND coalesce(r.rolname, 'PUBLIC') <> 'draqen_app'`, tables)
	col := column(t, e, `SELECT c.relname || '.' || a.attname || ' ' || coalesce(r.rolname, 'PUBLIC') FROM pg_class c JOIN pg_attribute a ON a.attrelid = c.oid, aclexplode(a.attacl) x LEFT JOIN pg_roles r ON r.oid = x.grantee
	  WHERE c.relnamespace = 'public'::regnamespace AND c.relname = ANY($1) AND coalesce(r.rolname, 'PUBLIC') <> 'draqen_app'
	  AND NOT (c.relname = 'workspace_members' AND r.rolname = 'draqen_definer' AND x.privilege_type = 'SELECT' AND a.attname IN ('workspace_id', 'user_id', 'member_type', 'status'))`, tables) // the four column SELECTs of issues.reassign_user (F04-U50)
	if len(rel)+len(col) > 0 {
		t.Errorf("privileges outside draqen_app: %v %v", rel, col)
	}
	for _, g := range tsv(t, identityGrants, 5) {
		if g[1] == "-" && g[2] == "-" && g[3] == "-" && g[4] == "no" {
			if got := column(t, e, `SELECT count(*)::text FROM pg_class c, aclexplode(c.relacl) x WHERE c.oid = $1::regclass AND x.grantee <> c.relowner`, g[0]); got[0] != "0" {
				t.Errorf("%s is closed and has %s grants", g[0], got[0])
			}
		}
	}
}

// The schema identity is usable by the app roles only, its functions are not executable by PUBLIC, only the helper functions are executable by draqen_app, no function of the
// unit is SECURITY DEFINER, and the registry table is read-only for the app and worker roles.
func TestIdentitySchemaFunctionsAndRegistry(t *testing.T) {
	e := setup(t)
	if got := column(t, e, `SELECT coalesce(r.rolname, 'PUBLIC') || ' ' || x.privilege_type FROM pg_namespace n, aclexplode(n.nspacl) x LEFT JOIN pg_roles r ON r.oid = x.grantee WHERE n.nspname = 'identity' AND x.grantee <> n.nspowner ORDER BY 1`); strings.Join(got, ",") != "draqen_app USAGE,draqen_worker USAGE" {
		t.Errorf("schema identity grants: %v", got)
	}
	if got := column(t, e, `SELECT p.proname FROM pg_proc p, aclexplode(coalesce(p.proacl, acldefault('f', p.proowner))) x WHERE p.pronamespace = 'identity'::regnamespace AND x.grantee = 0`); len(got) != 0 {
		t.Errorf("functions executable by PUBLIC: %v", got)
	}
	if got := column(t, e, `SELECT DISTINCT p.proname FROM pg_proc p, aclexplode(p.proacl) x WHERE p.pronamespace = 'identity'::regnamespace AND x.grantee = 'draqen_app'::regrole AND x.grantee <> p.proowner ORDER BY 1`); strings.Join(got, ",") != "atom_for,owner_missing,scope_target_exists" {
		t.Errorf("helper functions executable by draqen_app: %v", got)
	}
	if got := column(t, e, `SELECT p.proname FROM pg_proc p WHERE p.pronamespace = 'identity'::regnamespace AND p.prosecdef`); len(got) != 0 {
		t.Errorf("the unit creates no SECURITY DEFINER function, found %v", got)
	}
	if got := column(t, e, `SELECT coalesce(r.rolname, 'PUBLIC') || ' ' || x.privilege_type FROM pg_class c, aclexplode(c.relacl) x LEFT JOIN pg_roles r ON r.oid = x.grantee WHERE c.oid = 'identity.user_reference_columns'::regclass AND x.grantee <> c.relowner ORDER BY 1`); strings.Join(got, ",") != "draqen_app SELECT,draqen_worker SELECT" {
		t.Errorf("registry grants: %v", got)
	}
}
