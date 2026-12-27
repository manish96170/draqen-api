//go:build dbtest

package roles

import (
	"context"
	"testing"
)

// The platform module runs before config on a fresh install: the two config read functions must create without the config tables (plpgsql resolves the
// tables at the first call), and must work once the config module has run.
func TestConfigInstanceReadFunctionsCreateBeforeConfigTables(t *testing.T) {
	e := setupFS(t, copyWithout(t, "20261210050", "2026121006", "2026121008", "2026121012", "2026121013", "20261212090000_", "20261213120000_fk_", "20261212120", "20261214120", "20261215120", "20261217120", "20261219120", "20261217130", "20261221120000_", "20261223130000_", "20261224130000_", "20261225130000_", "20261226010000_", "20261226120", "20261227120")) // every config file, and the issues files (their cross-domain keys point at config tables)
	su, ctx := e.conn(t, "postgres", "draqen"), context.Background()
	var funcs, tables int
	if err := su.QueryRow(ctx, `SELECT count(*) FROM pg_proc p JOIN pg_language l ON l.oid = p.prolang
	  WHERE p.pronamespace = 'config'::regnamespace AND p.proname IN ('branding_public', 'list_blueprints') AND l.lanname = 'plpgsql'`).Scan(&funcs); err != nil || funcs != 2 {
		t.Fatalf("plpgsql functions after a platform-only install: %d (%v)", funcs, err)
	}
	if err := su.QueryRow(ctx, `SELECT count(*) FROM pg_class WHERE relnamespace = 'public'::regnamespace AND relname IN ('branding', 'blueprints')`).Scan(&tables); err != nil || tables != 0 {
		t.Fatalf("config tables exist in the platform-only install: %d (%v)", tables, err)
	}
	// config.USAGE for draqen_app comes with the config module, so the body is reached as the superuser (the definer still runs as draqen_definer)
	tx, err := su.Begin(ctx)
	if err != nil {
		t.Fatal(err)
	}
	if _, err := tx.Exec(ctx, `SELECT set_config('app.workspace_id', $1, true)`, wsA.String()); err != nil {
		t.Fatal(err)
	}
	if _, st := try(tx, `SELECT * FROM config.list_blueprints()`); st != "42P01" {
		t.Errorf("list_blueprints before the config tables: state %q, want 42P01", st)
	}
	_ = tx.Rollback(ctx)
	e.mig = nil
	e.migrateUp(t)
	e.configFixtureRows(t)
	tx2, done := inRole(e, t, "draqen_app", wsA.String())
	defer done()
	var n int
	if err := tx2.QueryRow(ctx, `SELECT count(*) FROM config.list_blueprints()`).Scan(&n); err != nil {
		t.Errorf("list_blueprints after the config module: %v", err)
	}
	var j string
	if err := tx2.QueryRow(ctx, `SELECT config.branding_public($1)::text`, wsA).Scan(&j); err != nil {
		t.Errorf("branding_public after the config module: %v", err)
	}
}

// branding_public reads the instance row as "the" row (workspace_id IS NULL): the catalog must guarantee at most one.
func TestConfigBrandingHasAtMostOneInstanceRow(t *testing.T) {
	e := setup(t)
	su, ctx := e.conn(t, "postgres", "draqen"), context.Background()
	var def string
	if err := su.QueryRow(ctx, `SELECT pg_get_indexdef(i.indexrelid) FROM pg_index i WHERE i.indrelid = 'public.branding'::regclass AND i.indisunique AND i.indpred IS NOT NULL
	  AND pg_get_indexdef(i.indexrelid) LIKE '%(scope)%' AND pg_get_indexdef(i.indexrelid) LIKE '%instance%'`).Scan(&def); err != nil {
		t.Fatalf("no partial unique index on the instance scope: %v", err)
	}
	var seeded int
	if err := su.QueryRow(ctx, `SELECT count(*) FROM branding WHERE workspace_id IS NULL`).Scan(&seeded); err != nil || seeded != 1 {
		t.Fatalf("instance rows after migration: %d (%v)", seeded, err)
	}
	if _, err := su.Exec(ctx, `INSERT INTO branding (id, scope, workspace_id) VALUES (gen_random_uuid(), 'instance', NULL)`); err == nil {
		t.Fatal("a second instance row was accepted")
	} else if st := sqlState(err); st != "23505" {
		t.Errorf("second instance row: state %q, want 23505", st)
	}
	if _, err := su.Exec(ctx, `INSERT INTO branding (id, scope, workspace_id) VALUES (gen_random_uuid(), 'workspace', NULL)`); err == nil {
		t.Error("a workspace-scoped row without a workspace was accepted")
	}
}
