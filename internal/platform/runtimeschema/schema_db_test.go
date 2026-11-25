package runtimeschema

import (
	"context"
	"fmt"
	"strings"
	"testing"

	"github.com/google/uuid"
	"github.com/jackc/pgx/v5"

	"github.com/manish96170/draqen-api/internal/platform/testkit"
)

var wsA, wsB = uuid.MustParse("aaaaaaaa-0000-4000-8000-00000000000a"), uuid.MustParse("bbbbbbbb-0000-4000-8000-00000000000b")

// inserts: one valid row per tenant table; $1 is the workspace. jobs needs the job_kinds row seeded by the owner step.
var inserts = map[string]string{
	"jobs":                            `INSERT INTO jobs (id, workspace_id, queue, kind) VALUES (gen_random_uuid(), $1, 'jobs-maintenance', 'test.kind')`,
	"daily_job_runs":                  `INSERT INTO daily_job_runs (workspace_id, job, day) VALUES ($1, 'j', '2026-11-24')`,
	"idempotency_keys":                `INSERT INTO idempotency_keys (workspace_id, credential_ref, scope, key, request_hash) VALUES ($1, 'system', 's', 'k', '\x00')`,
	"workspace_plans":                 `INSERT INTO workspace_plans (workspace_id) VALUES ($1)`,
	"workspace_entitlement_overrides": `INSERT INTO workspace_entitlement_overrides (id, workspace_id, feature_key, value, reason, created_by_id) VALUES (gen_random_uuid(), $1, 'test.feature', 'true', 'r', gen_random_uuid())`,
	"usage_counters":                  `INSERT INTO usage_counters (workspace_id, metric, period_start) VALUES ($1, 'api_requests', '2026-11-01')`,
	"rate_limit_buckets":              `INSERT INTO rate_limit_buckets (subject_kind, subject_id, dimension, workspace_id, level, capacity, leak_per_s, updated_at) VALUES ('user', gen_random_uuid()::text, 'requests', $1, 0, 10, 0.1, now())`,
	"rate_limit_overrides":            `INSERT INTO rate_limit_overrides (id, workspace_id, subject_kind, reason) VALUES (gen_random_uuid(), $1, 'workspace', 'r')`,
	"api_usage_hourly":                `INSERT INTO api_usage_hourly (workspace_id, hour, credential_kind, credential_id, endpoint) VALUES ($1, '2026-11-24 10:00:00+00', 'api_key', gen_random_uuid(), 'GET /v1/x')`,
	"feature_flags":                   `INSERT INTO feature_flags (id, key, workspace_id) VALUES (gen_random_uuid(), 'f', $1)`,
}

const seedInstance = `INSERT INTO job_kinds (key, queue, owner_domain, timeout_s, description) VALUES ('test.kind', 'jobs-maintenance', '06', 60, 'x');
INSERT INTO feature_registry (key, kind, category, default_value, enforced_in, owner_domain, description) VALUES ('test.feature', 'boolean', 'c', 'false', '{api}', '06', 'x');`

func tenantTx(t *testing.T, d *testkit.TestDB, ws string, fn func(ctx context.Context, tx pgx.Tx)) {
	t.Helper()
	ctx := context.Background()
	tx, err := d.Pool().Begin(ctx)
	if err != nil {
		t.Fatal(err)
	}
	defer func() { _ = tx.Rollback(ctx) }()
	if _, err := tx.Exec(ctx, "SELECT set_config('app.workspace_id', $1, true)", ws); err != nil {
		t.Fatal(err)
	}
	fn(ctx, tx)
}

// appInserts are the tenant tables the real draqen_app may write (privileges_db_test.go holds the full matrix); the others are exercised as the owner.
var appInserts = map[string]bool{"jobs": true, "idempotency_keys": true, "usage_counters": true, "api_usage_hourly": true}

func TestEveryTenantTableRefusesForeignWorkspace(t *testing.T) {
	d := testkit.NewDB(t)
	d.OwnerExec(t, seedInstance)
	for _, tb := range tenantTables {
		// the owner is subject to FORCE ROW LEVEL SECURITY too: the declared owner step sets workspace B's context for its own row
		d.OwnerExec(t, "SELECT set_config('app.workspace_id', '"+wsB.String()+"', true); "+strings.ReplaceAll(inserts[tb], "$1", "'"+wsB.String()+"'"))
	}
	for _, tb := range tenantTables {
		if !appInserts[tb] {
			ownerRLSProbe(t, d, tb)
			continue
		}
		tenantTx(t, d, wsA.String(), func(ctx context.Context, tx pgx.Tx) {
			if _, err := tx.Exec(ctx, inserts[tb], wsA); err != nil {
				t.Errorf("%s: own workspace refused: %v", tb, err)
			}
			if _, err := tx.Exec(ctx, "SAVEPOINT s"); err != nil {
				t.Fatal(err)
			}
			if _, err := tx.Exec(ctx, inserts[tb], uuid.New()); err == nil || !strings.Contains(err.Error(), "row-level security") {
				t.Errorf("%s: WITH CHECK accepted a foreign insert or wrong error: %v", tb, err)
			}
			_, _ = tx.Exec(ctx, "ROLLBACK TO s")
			var seen int
			if err := tx.QueryRow(ctx, fmt.Sprintf("SELECT count(*) FROM %s WHERE workspace_id = $1", tb), wsB).Scan(&seen); err != nil || seen != 0 {
				t.Errorf("%s: workspace A sees %d rows of B (err %v)", tb, seen, err)
			}
		})
		tenantTx(t, d, "", func(ctx context.Context, tx pgx.Tx) {
			var n int
			if err := tx.QueryRow(ctx, fmt.Sprintf("SELECT count(*) FROM %s", tb)).Scan(&n); err != nil || n != 0 {
				t.Errorf("%s: no workspace context returned %d rows (err %v)", tb, n, err)
			}
			if _, err := tx.Exec(ctx, inserts[tb], wsA); err == nil {
				t.Errorf("%s: insert without workspace context accepted", tb)
			}
		})
	}
}

// ownerRLSProbe proves the FORCE policy for a table the app role may not touch at all: as the owner in workspace A the row of B is invisible,
// a foreign insert is refused by the policy, and with no context nothing is visible.
func ownerRLSProbe(t *testing.T, d *testkit.TestDB, tb string) {
	t.Helper()
	foreign := strings.ReplaceAll(inserts[tb], "$1", "'"+uuid.NewString()+"'")
	d.OwnerExec(t, fmt.Sprintf(`DO $$ DECLARE n int; BEGIN
 PERFORM set_config('app.workspace_id', '%[2]s', true);
 SELECT count(*) INTO n FROM %[1]s WHERE workspace_id = '%[3]s';
 IF n <> 0 THEN RAISE EXCEPTION '%[1]s: A sees %% rows of B', n; END IF;
 BEGIN %[4]s; RAISE EXCEPTION '%[1]s: foreign insert accepted';
 EXCEPTION WHEN others THEN IF SQLERRM NOT LIKE '%%row-level security%%' THEN RAISE; END IF; END;
 PERFORM set_config('app.workspace_id', '', true);
 SELECT count(*) INTO n FROM %[1]s;
 IF n <> 0 THEN RAISE EXCEPTION '%[1]s: no context sees %% rows', n; END IF;
END $$`, tb, wsA.String(), wsB.String(), foreign))
}

func TestAllTablesForcedPartitionFreeAndCounted(t *testing.T) {
	d := testkit.NewDB(t)
	ctx := context.Background()
	rows, err := d.Pool().Query(ctx, `SELECT c.relname, c.relrowsecurity, c.relforcerowsecurity, c.relkind, c.relpersistence,
 EXISTS (SELECT 1 FROM pg_attribute a WHERE a.attrelid = c.oid AND a.attname = 'workspace_id' AND a.attnum > 0 AND NOT a.attisdropped),
 EXISTS (SELECT 1 FROM pg_constraint k WHERE k.conrelid = c.oid AND k.contype IN ('u', 'p') AND
   (SELECT array_agg(a.attname::text ORDER BY a.attname) FROM pg_attribute a WHERE a.attrelid = c.oid AND a.attnum = ANY (k.conkey)) = ARRAY['id', 'workspace_id']),
 (SELECT count(*) FROM pg_policy p WHERE p.polrelid = c.oid AND p.polwithcheck IS NOT NULL AND p.polcmd = '*' AND p.polroles = '{0}')
 FROM pg_class c JOIN pg_namespace n ON n.oid = c.relnamespace WHERE n.nspname = 'public' AND c.relname = ANY ($1)`,
		append(append([]string{}, instanceTables...), tenantTables...))
	if err != nil {
		t.Fatal(err)
	}
	defer rows.Close()
	seen := 0
	for rows.Next() {
		var name, kind, persist string
		var rls, force, ws, uniq bool
		var pol int
		if err := rows.Scan(&name, &rls, &force, &kind, &persist, &ws, &uniq, &pol); err != nil {
			t.Fatal(err)
		}
		seen++
		if kind != "r" {
			t.Errorf("%s: relkind %s, none of the runtime tables is partitioned in data-model 06", name, kind)
		}
		if ws && (!rls || !force || !uniq || pol != 1) {
			t.Errorf("%s: rls=%v force=%v unique(workspace_id,id)=%v all-command policies with CHECK=%d", name, rls, force, uniq, pol)
		}
		if !ws && (rls || force) {
			t.Errorf("%s: instance table must have no RLS (INST-RO)", name)
		}
		if (persist == "u") != (name == "rate_limit_buckets") {
			t.Errorf("%s: persistence %s (only rate_limit_buckets is UNLOGGED)", name, persist)
		}
	}
	if seen != len(instanceTables)+len(tenantTables) {
		t.Fatalf("found %d of %d runtime tables", seen, len(instanceTables)+len(tenantTables))
	}
	t.Logf("covered %d runtime tables (%d tenant, %d instance)", seen, len(tenantTables), len(instanceTables))
}
