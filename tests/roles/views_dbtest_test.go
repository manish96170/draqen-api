//go:build dbtest

package roles

import (
	"context"
	"testing"

	"github.com/jackc/pgx/v5"
)

func TestViewsAreOwnedByTheConstrainedDefiner(t *testing.T) {
	e := setup(t)
	e.seed(t)
	ctx := context.Background()
	su, app := e.conn(t, "postgres", "draqen"), e.conn(t, "draqen_app", "draqen")
	for _, v := range []string{"feature_flags_effective", "instance_config_public"} {
		var owner string
		var bypass, super bool
		if err := su.QueryRow(ctx, `SELECT r.rolname, r.rolbypassrls, r.rolsuper FROM pg_class c JOIN pg_roles r ON r.oid = c.relowner WHERE c.relname = $1`, v).Scan(&owner, &bypass, &super); err != nil {
			t.Fatal(err)
		}
		if owner != "draqen_definer" || bypass || super {
			t.Errorf("view %s is owned by %s (bypass=%v super=%v)", v, owner, bypass, super)
		}
	}
	for _, s := range []string{
		`INSERT INTO feature_flags (id, key, workspace_id, is_enabled) VALUES (gen_random_uuid(), 'only_b', '` + wsB.String() + `', true)`,
		`INSERT INTO feature_flags (id, key, workspace_id, is_enabled) VALUES (gen_random_uuid(), 'dflt', NULL, false)`,
		`INSERT INTO feature_flags (id, key, workspace_id, is_enabled) VALUES (gen_random_uuid(), 'dflt', '` + wsA.String() + `', true)`,
	} {
		if _, err := su.Exec(ctx, s); err != nil {
			t.Fatal(err)
		}
	}
	checkFlags(t, app, "baseline")
	// the reviewer's executor variations: none may matter, because the view runs as draqen_definer
	for label, s := range map[string][2]string{
		"migration role with BYPASSRLS":             {`ALTER ROLE draqen_migrate BYPASSRLS`, `ALTER ROLE draqen_migrate NOBYPASSRLS`},
		"migration role SET-only, no inherit":       {`REVOKE draqen_definer FROM draqen_migrate; GRANT draqen_definer TO draqen_migrate WITH SET TRUE, INHERIT FALSE`, `SELECT 1`},
		"migration role member of a BYPASSRLS role": {`CREATE ROLE neon_sim NOLOGIN BYPASSRLS; GRANT neon_sim TO draqen_migrate`, `REVOKE neon_sim FROM draqen_migrate; DROP ROLE neon_sim`},
		"migration role superuser":                  {`ALTER ROLE draqen_migrate SUPERUSER`, `ALTER ROLE draqen_migrate NOSUPERUSER`},
	} {
		if _, err := su.Exec(ctx, s[0]); err != nil {
			t.Fatalf("%s: %v", label, err)
		}
		checkFlags(t, app, label)
		if _, err := su.Exec(ctx, s[1]); err != nil {
			t.Fatalf("%s restore: %v", label, err)
		}
	}
	// a BYPASSRLS definer WOULD leak; the migration refuses to run with it, and the check can be run again at any time
	if _, err := su.Exec(ctx, `ALTER ROLE draqen_definer BYPASSRLS`); err != nil {
		t.Fatal(err)
	}
	if n, _ := flagCount(app, `SELECT count(*) FROM feature_flags_effective WHERE key = 'only_b'`, wsA.String()); n != 1 {
		t.Logf("a BYPASSRLS definer no longer leaks: %d (still refused by check_roles)", n)
	}
	if _, err := e.conn(t, "draqen_migrate", "draqen").Exec(ctx, `SELECT ops.check_roles()`); sqlState(err) != "42501" {
		t.Errorf("check_roles accepted a BYPASSRLS definer: %v", err)
	}
	_, _ = su.Exec(ctx, `ALTER ROLE draqen_definer NOBYPASSRLS`)
	// the secret columns of instance_config stay out of the view and out of every runtime role
	for _, q := range []string{`SELECT value_enc FROM instance_config_public`, `SELECT value_enc FROM instance_config`, `SELECT is_secret FROM instance_config`} {
		if _, err := app.Exec(ctx, q); err == nil {
			t.Errorf("app ran %q", q)
		}
	}
}

func flagCount(app *pgx.Conn, q, ws string) (int, error) {
	ctx := context.Background()
	tx, err := app.Begin(ctx)
	if err != nil {
		return -1, err
	}
	defer tx.Rollback(ctx)
	if ws != "" {
		if _, err := tx.Exec(ctx, `SELECT app.set_context($1::uuid, NULL, 'internal', 'user')`, ws); err != nil {
			return -1, err
		}
	}
	var n int
	err = tx.QueryRow(ctx, q).Scan(&n)
	return n, err
}

func checkFlags(t *testing.T, app *pgx.Conn, label string) {
	t.Helper()
	if n, err := flagCount(app, `SELECT count(*) FROM feature_flags_effective WHERE key = 'only_b'`, wsA.String()); err != nil || n != 0 {
		t.Errorf("%s: workspace A sees B's flag: %d %v", label, n, err)
	}
	if n, err := flagCount(app, `SELECT count(*) FROM feature_flags_effective WHERE key = 'only_b'`, wsB.String()); err != nil || n != 1 {
		t.Errorf("%s: workspace B misses its own flag: %d %v", label, n, err)
	}
	if n, err := flagCount(app, `SELECT count(*) FROM feature_flags_effective WHERE key = 'dflt' AND is_enabled AND NOT instance_default`, wsA.String()); err != nil || n != 1 {
		t.Errorf("%s: the tenant row must win over the instance default: %d %v", label, n, err)
	}
	if n, err := flagCount(app, `SELECT count(*) FROM feature_flags_effective WHERE key = 'dflt' AND NOT is_enabled AND instance_default`, wsB.String()); err != nil || n != 1 {
		t.Errorf("%s: workspace B must see the instance default: %d %v", label, n, err)
	}
	if n, err := flagCount(app, `SELECT count(*) FROM feature_flags_effective WHERE key = 'only_b'`, ""); err != nil || n != 0 {
		t.Errorf("%s: a bare session sees a tenant flag: %d %v", label, n, err)
	}
	if n, err := flagCount(app, `SELECT count(*) FROM feature_flags_effective WHERE key = 'dflt' AND instance_default`, ""); err != nil || n != 1 {
		t.Errorf("%s: a bare session must see the instance default: %d %v", label, n, err)
	}
}
