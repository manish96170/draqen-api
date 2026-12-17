//go:build dbtest

package roles

import (
	"context"
	"os"
	"testing"
)

const billingPrefix = "20261215020" // the two F25-U01 files and the platform docs.collab fix of the same unit

// F25-U01 on an empty database: the registry facts the F25 doc asks of 06 hold, and instance_health_state has exactly the documented shape and grants.
func TestF25U01RegistryAndHealthState(t *testing.T) {
	e := setup(t)
	for q, want := range map[string]string{
		`SELECT count(*)::text FROM feature_registry WHERE key IN ('members_all_admin', 'docs.collab', 'issues.max', 'teams.max')`:                                                                                             "4",
		`SELECT lock_mode || licensable::text FROM feature_registry WHERE key = 'docs.collab'`:                                                                                                                                 "hidetrue",
		`SELECT value::text FROM plan_entitlements WHERE plan_key = 'free' AND feature_key = 'members_all_admin'`:                                                                                                              "true",
		`SELECT count(*)::text FROM plan_entitlements WHERE plan_key <> 'free' AND feature_key = 'members_all_admin' AND value = 'true'::jsonb`:                                                                                "0",
		`SELECT value::text FROM instance_config WHERE key = 'addons.expiry_warn_days'`:                                                                                                                                        "7",
		`SELECT count(*)::text FROM instance_config WHERE key IN ('billing.provider', 'billing.currency', 'billing.trueup_basis', 'billing.credit_removed_seats', 'licence.grace_days')`:                                       "5",
		`SELECT count(*)::text FROM pg_attribute WHERE attrelid IN ('workspace_plans'::regclass) AND attname IN ('cancel_effective_at', 'grace_days')`:                                                                         "2",
		`SELECT count(*)::text FROM instance_health_state`:                                                                                                                                                                     "0",
		`SELECT relrowsecurity::text || (SELECT count(*)::text FROM pg_attribute WHERE attrelid = 'instance_health_state'::regclass AND attname = 'workspace_id') FROM pg_class WHERE oid = 'instance_health_state'::regclass`: "false0",
	} {
		if got := column(t, e, q); len(got) != 1 || got[0] != want {
			t.Errorf("%s: got %v, want %s", q, got, want)
		}
	}
	for _, m := range []string{"issues_active", "teams_active"} {
		if n := column(t, e, `SELECT 'x' FROM pg_constraint WHERE conrelid = 'usage_counters'::regclass AND contype = 'c' AND pg_get_constraintdef(oid) LIKE '%'''||$1||'''%'`, m); len(n) != 1 {
			t.Errorf("usage_counters.metric does not allow %s", m)
		}
	}
	healthGrants(t, e)
	healthChecks(t, e)
}

func healthGrants(t *testing.T, e *env) {
	t.Helper()
	ctx := context.Background()
	sys := e.conn(t, "draqen_system", "draqen")
	up := `INSERT INTO instance_health_state (component, status) VALUES ('db', 'ok') ON CONFLICT (component) DO UPDATE SET status = EXCLUDED.status, checked_at = now()`
	if _, err := sys.Exec(ctx, up); err != nil {
		t.Errorf("draqen_system upsert: %v", err)
	}
	if _, err := sys.Exec(ctx, `UPDATE instance_health_state SET status = 'degraded', detail = '{"v":1}', since = now(), checked_at = now() WHERE component = 'db'`); err != nil {
		t.Errorf("draqen_system update: %v", err)
	}
	for _, q := range []string{`UPDATE instance_health_state SET component = 'queue'`, `DELETE FROM instance_health_state`, `TRUNCATE instance_health_state`} {
		if _, err := sys.Exec(ctx, q); sqlState(err) != "42501" {
			t.Errorf("draqen_system %q: %v, want 42501", q, err)
		}
	}
	// draqen_instance is left out on purpose: it holds SELECT on instance_health_state (see billing_instance_role_dbtest_test.go)
	for _, r := range []string{"draqen_app", "draqen_worker", "draqen_authn", "draqen_public", "draqen_reporting", "draqen_rollup", "draqen_definer"} {
		if n := column(t, e, `SELECT 'x' WHERE has_any_column_privilege($1, 'instance_health_state', 'SELECT,INSERT,UPDATE,REFERENCES') OR has_table_privilege($1, 'instance_health_state', 'DELETE,TRUNCATE')`, r); len(n) != 0 {
			t.Errorf("%s holds a privilege on instance_health_state", r)
		}
	}
	app := e.conn(t, "draqen_app", "draqen")
	if _, err := app.Exec(ctx, `SELECT * FROM instance_health_state`); sqlState(err) != "42501" {
		t.Errorf("draqen_app SELECT: %v, want 42501", err)
	}
}

func healthChecks(t *testing.T, e *env) {
	t.Helper()
	su := e.conn(t, "postgres", "draqen")
	ctx := context.Background()
	ok := func(c string) {
		if _, err := su.Exec(ctx, `INSERT INTO instance_health_state (component, status) VALUES ($1, 'unknown')`, c); err != nil {
			t.Errorf("component %s: %v", c, err)
		}
	}
	for _, c := range []string{"queue", "storage", "email", "realtime", "outbox", "jobs", "licence", "partitions", "billing_provider"} {
		ok(c)
	}
	if _, err := su.Exec(ctx, `INSERT INTO instance_health_state (component, status) VALUES ('bogus', 'ok')`); sqlState(err) != "23514" {
		t.Errorf("unknown component: %v, want 23514", err)
	}
	if _, err := su.Exec(ctx, `INSERT INTO instance_health_state (component, status) VALUES ('db', 'bogus')`); sqlState(err) != "23514" {
		t.Errorf("unknown status: %v, want 23514", err)
	}
	if _, err := su.Exec(ctx, `INSERT INTO instance_health_state (component, status) VALUES ('db', 'ok')`); sqlState(err) != "23505" {
		t.Errorf("duplicate component: %v, want 23505", err)
	}
	if got := column(t, e, `SELECT detail::text FROM instance_health_state WHERE component = 'queue'`); got[0] != "{}" {
		t.Errorf("default detail %v", got)
	}
}

// F25-U01 on a populated database: the migrations before F25 ran and operators changed instance_config; the F25 files then roll forward without
// touching any operator value, and a second run of the same seed statements changes nothing.
func TestF25U01RollsForwardOnAPopulatedDatabase(t *testing.T) {
	e := setupFS(t, copyWithout(t, billingPrefix, "20261218020"))
	su := e.conn(t, "postgres", "draqen")
	ctx := context.Background()
	seed, err := os.ReadFile(root + "/testdata/billing/registry_seed.sql")
	if err != nil {
		t.Fatal(err)
	}
	if _, err := su.Exec(ctx, string(seed)); err != nil {
		t.Fatal(err)
	}
	if got := column(t, e, regRow("docs.collab")); got[0] != "write_blockfalse" {
		t.Fatalf("before the fix docs.collab is %v", got)
	}
	others := column(t, e, regOthers)[0]
	e.mig = nil
	if n := e.migrateUp(t); n != 5 {
		t.Fatalf("rolled forward %d files, want the 3 files of F25-U01 and the 2 of F25-instance-role", n)
	}
	if got := column(t, e, regRow("docs.collab")); got[0] != "hidetrue" {
		t.Errorf("docs.collab after roll-forward: %v, want hidetrue", got)
	}
	if got := column(t, e, regOthers); got[0] != others {
		t.Errorf("another feature_registry row changed by the fix")
	}
	want := map[string]string{"addons.expiry_warn_days": "14", "billing.currency": `"eur"`, "billing.provider": `"manual"`, "billing.trueup_basis": `"eod"`}
	for k, v := range want {
		if got := column(t, e, `SELECT value::text FROM instance_config WHERE key = $1`, k); len(got) != 1 || got[0] != v {
			t.Errorf("%s: got %v, want %s", k, got, v)
		}
	}
	if got := column(t, e, `SELECT version::text FROM instance_config WHERE key = 'billing.currency'`); got[0] != "2" {
		t.Errorf("billing.currency version %v, want 2 (untouched)", got)
	}
	for _, f := range []string{"billing/20261215020100_registry_additions.sql", "platform/20261215020200_docs_collab_registry_fix.sql"} {
		b, err := os.ReadFile(root + "/db/migrations/" + f)
		if err != nil {
			t.Fatal(err)
		}
		if _, err := su.Exec(ctx, string(b)); err != nil {
			t.Fatalf("second run of %s: %v", f, err)
		}
	}
	if got := column(t, e, `SELECT value::text FROM instance_config WHERE key = 'addons.expiry_warn_days'`); got[0] != "14" {
		t.Errorf("second run overwrote the operator value: %v", got)
	}
	if n := e.migrateUp(t); n != 0 {
		t.Errorf("a further run applied %d files", n)
	}
}

func regRow(key string) string {
	return `SELECT lock_mode || licensable::text FROM feature_registry WHERE key = '` + key + `'`
}

// regOthers is one digest of every feature_registry row except docs.collab.
const regOthers = `SELECT md5(string_agg(to_jsonb(r)::text, '|' ORDER BY key)) FROM feature_registry r WHERE key <> 'docs.collab'`
