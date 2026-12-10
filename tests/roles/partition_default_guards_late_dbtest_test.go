//go:build dbtest

package roles

import (
	"context"
	"testing"
	"time"
)

// Every DEFAULT partition of the registry has a gate row and the count and truncate triggers of ops.partition_default_guard, so a table added without a guard fails here.
func TestEveryDefaultPartitionIsGuarded(t *testing.T) {
	e := setup(t)
	got := column(t, e, `SELECT r.partition_name FROM partition_registry r WHERE r.partition_name LIKE '%\_default'
	  AND (NOT EXISTS (SELECT 1 FROM partition_gate g WHERE g.parent_table = r.parent_table)
	    OR (SELECT count(*) FROM pg_trigger t WHERE t.tgrelid = ('public.' || r.partition_name)::regclass AND NOT t.tgisinternal AND t.tgenabled = 'O'
	        AND t.tgfoid = 'ops.partition_default_guard()'::regprocedure AND t.tgname IN ('partition_default_count', 'partition_default_truncate')) <> 2)
	  ORDER BY 1`)
	if len(got) != 0 {
		t.Errorf("unguarded default partitions: %v", got)
	}
	if n := column(t, e, `SELECT (count(*) >= 8)::text FROM partition_registry WHERE partition_name LIKE '%\_default'`); n[0] != "true" {
		t.Errorf("fewer than eight default partitions are registered")
	}
	for _, p := range []string{"integration_event_receipts", "rule_runs", "rule_run_actions"} {
		if rows, state := u67Gate(t, e, p); rows != 0 || state != "open" {
			t.Errorf("%s gate on a clean database: %d %s", p, rows, state)
		}
	}
	if got := column(t, e, `SELECT count(*)::text FROM pg_proc p, aclexplode(p.proacl) x WHERE p.oid = 'ops.partition_default_guard()'::regprocedure AND x.grantee <> 'draqen_definer'::regrole`); got[0] != "0" {
		t.Errorf("the guard function keeps a grant besides its owner: %s", got[0])
	}
}

// A row routed to the DEFAULT partition of integration_event_receipts flips its gate, a TRUNCATE clears it; the other gates are untouched.
func TestIntegrationReceiptsDefaultPartitionFlipsItsGate(t *testing.T) {
	e := setup(t)
	su, ctx := e.conn(t, "postgres", "draqen"), context.Background()
	far := time.Date(2035, 1, 1, 0, 0, 0, 0, time.UTC)
	if _, err := su.Exec(ctx, `INSERT INTO integration_event_receipts (id, created_at, workspace_id, integration_id, provider_delivery_id, event_type, status, payload_sha256)
	  VALUES (gen_random_uuid(), $1, gen_random_uuid(), gen_random_uuid(), 'd1', 'push', 'processed', decode(repeat('ab', 32), 'hex'))`, far); err != nil {
		t.Fatal(err)
	}
	if rows, state := u67Gate(t, e, "integration_event_receipts"); rows != 1 || state != "block" {
		t.Fatalf("gate = %d %s", rows, state)
	}
	if rows, state := u67Gate(t, e, "rule_runs"); rows != 0 || state != "open" {
		t.Fatalf("another gate moved: %d %s", rows, state)
	}
	if _, err := su.Exec(ctx, `TRUNCATE integration_event_receipts_default`); err != nil {
		t.Fatal(err)
	}
	if rows, state := u67Gate(t, e, "integration_event_receipts"); rows != 0 || state != "open" {
		t.Fatalf("after truncate = %d %s", rows, state)
	}
}
