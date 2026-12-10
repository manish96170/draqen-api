//go:build dbtest

package roles

import (
	"context"
	_ "embed"
	"strings"
	"testing"
)

//go:embed testdata/config_fixture.sql
var configFixture string

// configTenantTables are the 23 tables with a workspace_id column.
func configTenantTables(t testing.TB) []string {
	has := map[string]bool{}
	for _, f := range parseTSV(configColumns, 6) {
		if f[1] == "workspace_id" {
			has[f[0]] = true
		}
	}
	var out []string
	for _, n := range configTables() {
		if has[n] {
			out = append(out, n)
		}
	}
	return out
}

// configFixtureRows creates the identity and config rows of wsA and wsB (superuser: RLS off, triggers and keys on).
func (e *env) configFixtureRows(t testing.TB) {
	t.Helper()
	e.idFixture(t)
	su := e.conn(t, "postgres", "draqen")
	for _, ws := range []string{wsA.String(), wsB.String()} {
		if _, err := su.Exec(context.Background(), strings.ReplaceAll(configFixture, ":WS:", ws)); err != nil {
			t.Fatalf("config fixture %s: %v", ws, err)
		}
	}
}

// configRLSProblems: RLS enabled and forced, the canonical policy of config_epochs (the platform reference) on every tenant table, none on the two instance tables, and the
// instance-row and active-domain policies exist for the definer role only.
func configRLSProblems(t testing.TB, e *env) []string {
	var out []string
	ref := column(t, e, `SELECT coalesce(pg_get_expr(polqual, polrelid), '') || ' / ' || coalesce(pg_get_expr(polwithcheck, polrelid), '') FROM pg_policy WHERE polrelid = 'config_epochs'::regclass AND polname = 'ws_isolation'`)
	if len(ref) != 1 {
		return []string{"no reference policy"}
	}
	for _, tbl := range configTenantTables(t) {
		if got := column(t, e, `SELECT relrowsecurity::text || relforcerowsecurity::text FROM pg_class WHERE oid = $1::regclass`, tbl); got[0] != "truetrue" {
			out = append(out, tbl+": RLS enabled+forced = "+got[0])
		}
		got := column(t, e, `SELECT coalesce(pg_get_expr(polqual, polrelid), '') || ' / ' || coalesce(pg_get_expr(polwithcheck, polrelid), '') FROM pg_policy WHERE polrelid = $1::regclass AND polname = 'ws_isolation' AND polcmd = '*' AND polpermissive AND polroles = '{0}'`, tbl)
		if len(got) != 1 || got[0] != ref[0] {
			out = append(out, tbl+": tenant policy "+strings.Join(got, ";"))
		}
	}
	for _, tbl := range []string{"languages", "blueprint_trusted_keys"} {
		if got := column(t, e, `SELECT relrowsecurity::text FROM pg_class WHERE oid = $1::regclass`, tbl); got[0] != "false" {
			out = append(out, tbl+" has RLS")
		}
	}
	got := column(t, e, `SELECT c.relname || '|' || p.polname || '|' || p.polcmd::text || '|' || pg_get_expr(p.polqual, p.polrelid) FROM pg_policy p JOIN pg_class c ON c.oid = p.polrelid
	  WHERE p.polname <> 'ws_isolation' AND c.relname = ANY($1) AND p.polroles = ARRAY['draqen_definer'::regrole::oid]`, configTables())
	if len(got) != 4 {
		out = append(out, "definer policies: "+strings.Join(got, ";"))
	}
	if got := column(t, e, `SELECT count(*)::text FROM pg_policy p JOIN pg_class c ON c.oid = p.polrelid WHERE c.relname = ANY($1) AND p.polname <> 'ws_isolation'`, configTables()); got[0] != "4" {
		out = append(out, "unexpected extra policies: "+got[0])
	}
	return out
}

func TestConfigRLSEnabledForcedAndPolicy(t *testing.T) {
	e := setup(t)
	if n := len(configTenantTables(t)); n != 23 {
		t.Errorf("%d tenant tables, want 23", n)
	}
	for _, p := range configRLSProblems(t, e) {
		t.Error(p)
	}
}

// A bare session reads nothing; with a context only the own workspace is visible (instance rows with a NULL workspace never); a row of another workspace cannot be written.
func TestConfigTenantIsolationOfEveryTable(t *testing.T) {
	e := setup(t)
	e.configFixtureRows(t)
	ctx := context.Background()
	su := e.conn(t, "postgres", "draqen")
	for _, tbl := range configTenantTables(t) {
		var a, b, inst int
		if err := su.QueryRow(ctx, `SELECT count(*) FILTER (WHERE workspace_id = $1), count(*) FILTER (WHERE workspace_id = $2), count(*) FILTER (WHERE workspace_id IS NULL) FROM `+tbl, wsA, wsB).Scan(&a, &b, &inst); err != nil || a == 0 || b == 0 {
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
		var own, other, nul int
		if err := tx.QueryRow(ctx, `SELECT count(*) FILTER (WHERE workspace_id = $1), count(*) FILTER (WHERE workspace_id = $2), count(*) FILTER (WHERE workspace_id IS NULL) FROM `+tbl, wsA, wsB).Scan(&own, &other, &nul); err != nil || own != a || other != 0 || nul != 0 {
			t.Errorf("%s: context A sees own=%d (want %d) other=%d instance=%d (%v)", tbl, own, a, other, nul, err)
		}
		done()
		tx, doneRaw := idTx(e, t, wsA, nil, true, true)
		if _, st := try(tx, `INSERT INTO `+tbl+` (workspace_id) VALUES ($1)`, wsB); st != "42501" {
			t.Errorf("%s: insert of a row of workspace B as A: state %q, want 42501", tbl, st)
		}
		if rows, st := try(tx, `UPDATE `+tbl+` SET workspace_id = workspace_id WHERE workspace_id = $1`, wsB); rows != 0 {
			t.Errorf("%s: update of B rows as A touched %d (%q)", tbl, rows, st)
		}
		if rows, st := try(tx, `DELETE FROM `+tbl+` WHERE workspace_id = $1`, wsB); rows != 0 {
			t.Errorf("%s: delete of B rows as A removed %d (%q)", tbl, rows, st)
		}
		doneRaw()
	}
}

// The instance branding row exists once (seeded, every attribute NULL), tenants cannot see or change it, and the definer role reads it.
func TestConfigInstanceRows(t *testing.T) {
	e := setup(t)
	if got := column(t, e, `SELECT scope || '|' || (workspace_id IS NULL)::text || '|' || (app_name IS NULL)::text FROM branding`); len(got) != 1 || got[0] != "instance|true|true" {
		t.Errorf("instance branding row: %v", got)
	}
	tx, done := inRole(e, t, "draqen_app", wsA.String())
	defer done()
	if n, st := try(tx, `UPDATE branding SET app_name = 'x'`); n != 0 || st != "" {
		t.Errorf("tenant update of the instance row: %d %q", n, st)
	}
	if n, st := try(tx, `INSERT INTO branding (id, scope, workspace_id) VALUES (gen_random_uuid(), 'instance', NULL)`); st != "42501" {
		t.Errorf("tenant insert of an instance row: %d %q", n, st)
	}
	d := e.conn(t, "postgres", "draqen")
	if _, err := d.Exec(context.Background(), `SET ROLE draqen_definer`); err != nil {
		t.Fatal(err)
	}
	var n int
	err := d.QueryRow(context.Background(), `SELECT count(*) FROM branding`).Scan(&n)
	_, _ = d.Exec(context.Background(), `RESET ROLE`)
	if err != nil || n != 1 {
		t.Errorf("definer sees %d instance rows (%v)", n, err)
	}
}
