//go:build dbtest

package roles

import (
	"context"
	"slices"
	"testing"
)

// The replacement of the definer-owned app.set_context kept everything the roles contract demands (data-model/01 3.0.3 and 4.5): owner, pinned
// search_path, EXECUTE for the two runtime roles only, nothing for PUBLIC, and no CREATE left on the schema; the migration role itself still cannot
// redefine it (the file needed SET LOCAL ROLE draqen_definer, so that path stays the only one).
func TestSetContextStaysOwnedByTheDefinerAfterTheReplacement(t *testing.T) {
	e := setup(t)
	ctx := context.Background()
	su := e.conn(t, "postgres", "draqen")
	var owner string
	var secdef bool
	var cfg, acl []string
	if err := su.QueryRow(ctx, `SELECT pg_get_userbyid(proowner), prosecdef, coalesce(proconfig, '{}'), coalesce(proacl::text[], '{}') FROM pg_proc WHERE oid = 'app.set_context(uuid, uuid, text, text, uuid, boolean)'::regprocedure`).Scan(&owner, &secdef, &cfg, &acl); err != nil {
		t.Fatal(err)
	}
	slices.Sort(acl)
	if owner != "draqen_definer" || !secdef || !slices.Equal(cfg, []string{"search_path=pg_catalog"}) {
		t.Errorf("owner %s secdef %v config %v", owner, secdef, cfg)
	}
	if want := []string{"draqen_app=X/draqen_definer", "draqen_definer=X/draqen_definer", "draqen_worker=X/draqen_definer"}; !slices.Equal(acl, want) {
		t.Errorf("EXECUTE grants %v, want exactly %v (no PUBLIC)", acl, want)
	}
	var create bool
	if err := su.QueryRow(ctx, `SELECT has_schema_privilege('draqen_definer', 'app', 'CREATE') OR has_schema_privilege('draqen_definer', 'public', 'CREATE')`).Scan(&create); err != nil || create {
		t.Errorf("the definer kept CREATE on a schema: %v %v", create, err)
	}
	mig := e.conn(t, "draqen_migrate", "draqen")
	if _, err := mig.Exec(ctx, `SELECT ops.check_roles(true)`); err != nil {
		t.Errorf("final role audit: %v", err)
	}
	if _, err := mig.Exec(ctx, `CREATE OR REPLACE FUNCTION app.set_context(p_ws uuid, p_user uuid, p_member_type text, p_actor_type text, p_view_as uuid DEFAULT NULL, p_is_admin boolean DEFAULT false)
	  RETURNS TABLE (roles_epoch bigint, authz_epoch bigint) LANGUAGE sql AS $f$ SELECT 1::bigint, 1::bigint $f$`); sqlState(err) != "42501" {
		t.Errorf("the migration role redefined the definer-owned function: %v", err)
	}
	if _, err := e.conn(t, "draqen_app", "draqen").Exec(ctx, `SET ROLE draqen_definer`); sqlState(err) != "42501" {
		t.Errorf("the app role can become the definer: %v", err)
	}
}

// the grants of 20260101000610 as rows of the shared matrix (TestGrantMatrix, TestEveryRelationIsAccountedFor)
func init() {
	for _, c := range []struct{ rel, col string }{{"authz_roles_epochs", "roles_epoch"}, {"authz_subject_epochs", "authz_epoch"}} {
		matrix = append(matrix,
			want{"draqen_app", c.rel, "SELECT", c.col, true}, want{"draqen_app", c.rel, "INSERT", "workspace_id", true}, want{"draqen_app", c.rel, "INSERT", c.col, false},
			want{"draqen_app", c.rel, "UPDATE", c.col, true}, want{"draqen_app", c.rel, "UPDATE", "workspace_id", false}, want{"draqen_app", c.rel, "DELETE", "", false},
			want{"draqen_worker", c.rel, "SELECT", c.col, false}, want{"draqen_system", c.rel, "SELECT", c.col, false}, want{"draqen_reporting", c.rel, "SELECT", c.col, false},
			want{"draqen_definer", c.rel, "SELECT", c.col, true}, want{"draqen_definer", c.rel, "UPDATE", c.col, false}, want{"draqen_definer", c.rel, "INSERT", "", false})
	}
}
