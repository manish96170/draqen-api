//go:build dbtest

package roles

import (
	"context"
	"strings"
	"testing"

	"github.com/google/uuid"
	"github.com/jackc/pgx/v5"
)

// idTx opens a transaction as draqen_app with the context of ws (admin lifts the own-session policy of user_sessions). With noTriggers the transaction starts on the
// superuser connection with session_replication_role = replica and then SET LOCAL ROLE draqen_app: triggers and foreign keys are off, RLS and grants of the app role apply,
// so a refusal can only come from the policy or the privilege.
func idTx(e *env, t testing.TB, ws uuid.UUID, user any, admin, noTriggers bool) (pgx.Tx, func()) {
	t.Helper()
	ctx := context.Background()
	role := "draqen_app"
	if noTriggers {
		role = "postgres"
	}
	tx, err := e.conn(t, role, "draqen").Begin(ctx)
	if err != nil {
		t.Fatal(err)
	}
	pre := []string{`SELECT 1`}
	if noTriggers {
		pre = []string{`SET LOCAL session_replication_role = replica`, `SET LOCAL ROLE draqen_app`}
	}
	for _, q := range pre {
		if _, err := tx.Exec(ctx, q); err != nil {
			t.Fatalf("%s: %v", q, err)
		}
	}
	if _, err := tx.Exec(ctx, `SELECT app.set_context($1, $2, 'internal', 'user', NULL, $3)`, ws, user, admin); err != nil {
		t.Fatalf("context: %v", err)
	}
	return tx, func() { _ = tx.Rollback(ctx) }
}

// globalRLS are the tables without workspace_id that still carry ENABLE and FORCE RLS (closed or policy-guarded); permission_atoms is the read-only catalogue without RLS.
var globalRLS = []string{"users", "workspaces", "auth_identities", "local_credentials", "auth_signing_keys", "organizations", "instance_admins", "instance_auth_realms", "instance_sessions"}

func idTenantTables(t testing.TB) []string {
	var out []string
	has := map[string]bool{}
	for _, f := range tsv(t, identityColumns, 6) {
		if f[1] == "workspace_id" {
			has[f[0]] = true
		}
	}
	for _, n := range identityTables(t) {
		if has[n] {
			out = append(out, n)
		}
	}
	return out
}

// F02-48 (step 17): RLS is enabled and forced on every tenant table and every other identity table that holds data, the tenant policy has the DEC-1 form of the platform
// tables (read from config_epochs, the reference), and no runtime role can reach the tables that no policy opens.
func TestIdentityRLSEnabledForcedAndPolicy(t *testing.T) {
	e := setup(t)
	ref := column(t, e, `SELECT pg_get_expr(polqual, polrelid) || ' / ' || pg_get_expr(polwithcheck, polrelid) FROM pg_policy WHERE polrelid = 'config_epochs'::regclass AND polname = 'ws_isolation'`)
	if len(ref) != 1 || !strings.Contains(ref[0], "app.workspace_id") {
		t.Fatalf("reference policy: %v", ref)
	}
	tenant := idTenantTables(t)
	if len(tenant) != 34 {
		t.Errorf("%d tenant tables, want 34", len(tenant))
	}
	for _, tbl := range tenant {
		if got := column(t, e, `SELECT relrowsecurity::text || relforcerowsecurity::text FROM pg_class WHERE oid = $1::regclass`, tbl); got[0] != "truetrue" {
			t.Errorf("%s: RLS enabled+forced = %s", tbl, got[0])
		}
		got := column(t, e, `SELECT pg_get_expr(polqual, polrelid) || ' / ' || pg_get_expr(polwithcheck, polrelid) FROM pg_policy WHERE polrelid = $1::regclass AND polname = 'ws_isolation' AND polcmd = '*' AND polpermissive AND polroles = '{0}'`, tbl)
		if len(got) != 1 || got[0] != ref[0] {
			t.Errorf("%s: tenant policy %v, want %q", tbl, got, ref[0])
		}
	}
	for _, tbl := range globalRLS {
		if got := column(t, e, `SELECT relrowsecurity::text || relforcerowsecurity::text FROM pg_class WHERE oid = $1::regclass`, tbl); got[0] != "truetrue" {
			t.Errorf("%s: RLS enabled+forced = %s", tbl, got[0])
		}
	}
	if got := column(t, e, `SELECT relrowsecurity::text FROM pg_class WHERE oid = 'permission_atoms'::regclass`); got[0] != "false" {
		t.Errorf("permission_atoms is the catalogue without RLS, got %s", got[0])
	}
	// closed tables: RLS forced and no policy at all
	for _, tbl := range []string{"local_credentials", "auth_signing_keys", "instance_admins", "instance_auth_realms", "instance_sessions"} {
		if got := column(t, e, `SELECT count(*)::text FROM pg_policy WHERE polrelid = $1::regclass`, tbl); got[0] != "0" {
			t.Errorf("%s has %s policies, want none", tbl, got[0])
		}
	}
	if got := column(t, e, `SELECT polname FROM pg_policy WHERE polrelid = 'user_sessions'::regclass AND NOT polpermissive`); len(got) != 1 || got[0] != "own_or_admin" {
		t.Errorf("user_sessions restrictive policy: %v", got)
	}
}

// A bare session reads and changes nothing in any tenant table; with a context only the own workspace is visible; a row of another workspace cannot be written.
func TestIdentityTenantIsolationOfEveryTable(t *testing.T) {
	e := setup(t)
	e.idFixture(t)
	ctx := context.Background()
	su := e.conn(t, "postgres", "draqen")
	for _, tbl := range idTenantTables(t) {
		var a, b int
		if err := su.QueryRow(ctx, `SELECT count(*) FILTER (WHERE workspace_id = $1), count(*) FILTER (WHERE workspace_id = $2) FROM `+tbl, wsA, wsB).Scan(&a, &b); err != nil || a == 0 || b == 0 {
			t.Errorf("%s: fixture rows A=%d B=%d (%v)", tbl, a, b, err)
			continue
		}
		bare, doneBare := inRole(e, t, "draqen_app", "empty")
		var n int
		if err := bare.QueryRow(ctx, `SELECT count(*) FROM `+tbl).Scan(&n); err != nil || n != 0 {
			t.Errorf("%s: bare session sees %d rows (%v)", tbl, n, err)
		}
		doneBare()
		tx, done := idTx(e, t, wsA, nil, true, false)
		var own, other int
		if err := tx.QueryRow(ctx, `SELECT count(*) FILTER (WHERE workspace_id = $1), count(*) FILTER (WHERE workspace_id = $2) FROM `+tbl, wsA, wsB).Scan(&own, &other); err != nil || own != a || other != 0 {
			t.Errorf("%s: context A sees own=%d (want %d) other=%d (%v)", tbl, own, a, other, err)
		}
		done()
		raw, doneRaw := idTx(e, t, wsA, nil, true, true)
		tx = raw
		if _, st := try(tx, `INSERT INTO `+tbl+` (workspace_id) VALUES ($1)`, wsB); st != "42501" {
			t.Errorf("%s: insert of a row of workspace B as A: state %q, want 42501", tbl, st)
		}
		if rows, st := try(tx, `UPDATE `+tbl+` SET workspace_id = workspace_id WHERE workspace_id = $1`, wsB); rows != 0 {
			t.Errorf("%s: update of workspace B rows as A touched %d (state %q)", tbl, rows, st)
		}
		if rows, st := try(tx, `DELETE FROM `+tbl+` WHERE workspace_id = $1`, wsB); rows != 0 {
			t.Errorf("%s: delete of workspace B rows as A removed %d (state %q)", tbl, rows, st)
		}
		doneRaw()
	}
}
