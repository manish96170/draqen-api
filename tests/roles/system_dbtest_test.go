//go:build dbtest

package roles

import (
	"context"
	"strings"
	"testing"

	"github.com/jackc/pgx/v5"
)

// The tenant tables the system role may touch at all, and what it may see of them. Everything else must refuse SELECT * outright.
// There is no exception: rate_limit_buckets is closed to the system role (D3, migration 520); the limiter uses definer functions.
var systemMayReadStar = map[string]string{"consumer_inbox": "nil", "daily_job_runs": "nil", "audit_chain_heads": "exception", "audit_anchors": "exception"}

func isPartitionOf(rel string, parents ...string) bool {
	for _, p := range parents {
		if strings.HasPrefix(rel, p+"_") {
			return true
		}
	}
	return false
}

// B01 (data-model/01 4.5 test 4): draqen_system cannot SELECT * from any tenant table, partitions included. Where the table-level grant is whole
// (consumer_inbox, daily_job_runs) the policy limits the system role to nil-workspace rows, so no tenant row is ever returned.
func TestSystemCannotSelectStarFromTenantTables(t *testing.T) {
	e := setup(t)
	e.seed(t)
	sys := e.conn(t, "draqen_system", "draqen")
	tables := column(t, e, `SELECT c.relname FROM pg_class c JOIN pg_attribute a ON a.attrelid = c.oid AND a.attname = 'workspace_id' AND NOT a.attisdropped
	  WHERE c.relkind IN ('r', 'p') AND c.relnamespace = 'public'::regnamespace`)
	if len(tables) < 90 {
		t.Fatalf("only %d tenant relations seen", len(tables))
	}
	var denied, nilOnly, exceptions int
	for _, tbl := range tables {
		base := tbl
		for _, p := range []string{"consumer_inbox", "daily_job_runs"} {
			if tbl == p || isPartitionOf(tbl, p) {
				base = p
			}
		}
		leaked, err := foreignRows(t, sys, tbl)
		if err == nil && len(leaked) > 0 && systemMayReadStar[base] != "exception" {
			t.Errorf("draqen_system read tenant rows of %s through SELECT *: %v", tbl, leaked)
		}
		switch {
		case sqlState(err) == "42501":
			if systemMayReadStar[base] != "" && systemMayReadStar[base] != "exception" && tbl == base && tbl != "partition_registry" {
				t.Errorf("%s: the nil-workspace system path is closed", tbl)
			}
			denied++
		case err != nil:
			t.Errorf("%s: %v", tbl, err)
		case systemMayReadStar[base] == "nil":
			nilOnly++
		case systemMayReadStar[base] == "exception":
			exceptions++
		default:
			t.Errorf("draqen_system SELECT * on %s succeeded and the table is not an allowed system path", tbl)
		}
	}
	t.Logf("system SELECT * over %d tenant relations: %d refused, %d nil-workspace only, %d documented exception", len(tables), denied, nilOnly, exceptions)
	systemColumnDenials(t, sys)
}

// foreignRows runs SELECT * through a subquery and returns the workspace ids of every non-nil row it got back.
func foreignRows(t *testing.T, c *pgx.Conn, tbl string) ([]string, error) {
	t.Helper()
	rows, err := c.Query(context.Background(), `SELECT workspace_id FROM (SELECT * FROM public.`+tbl+`) s`)
	if err != nil {
		return nil, err
	}
	defer rows.Close()
	var leaked []string
	for rows.Next() {
		var ws *string
		if err := rows.Scan(&ws); err != nil {
			t.Fatal(err)
		}
		if ws != nil && *ws != "00000000-0000-0000-0000-000000000000" {
			leaked = append(leaked, *ws)
		}
	}
	return leaked, rows.Err()
}

func systemColumnDenials(t *testing.T, sys *pgx.Conn) {
	t.Helper()
	ctx := context.Background()
	for _, q := range []string{`SELECT envelope FROM outbox`, `SELECT envelope FROM outbox_default`, `SELECT payload_ref FROM outbox`, `SELECT entity_id FROM outbox`, `SELECT * FROM outbox`, `SELECT row_to_json(o) FROM outbox o`,
		`SELECT payload FROM jobs`, `SELECT result FROM jobs`, `SELECT session_id FROM audit_log`, `SELECT request_id FROM audit_log`} {
		if _, err := sys.Exec(ctx, q); sqlState(err) != "42501" {
			t.Errorf("system role ran %q: %v", q, err)
		}
	}
	var n int
	if err := sys.QueryRow(ctx, `SELECT count(*) FROM outbox WHERE relayed_at IS NULL`).Scan(&n); err != nil || n != 2 {
		t.Errorf("the relay metadata path must keep working across tenants: %d %v", n, err)
	}
}

// The system role reaches only nil-workspace rows of consumer_inbox and daily_job_runs; tenant rows are not readable and not insertable.
func TestSystemNilWorkspaceOnlyTables(t *testing.T) {
	e := setup(t)
	e.seed(t)
	ctx := context.Background()
	su, sys := e.conn(t, "postgres", "draqen"), e.conn(t, "draqen_system", "draqen")
	if _, err := su.Exec(ctx, `INSERT INTO consumer_inbox (consumer, event_id, workspace_id) VALUES ('sysc', gen_random_uuid(), NULL)`); err != nil {
		t.Fatal(err)
	}
	var all, nils int
	if err := sys.QueryRow(ctx, `SELECT count(*), count(*) FILTER (WHERE workspace_id IS NULL) FROM consumer_inbox`).Scan(&all, &nils); err != nil || all != 1 || nils != 1 {
		t.Fatalf("consumer_inbox as system: all=%d nil=%d %v", all, nils, err)
	}
	if err := sys.QueryRow(ctx, `SELECT count(*) FROM daily_job_runs`).Scan(&all); err != nil || all != 0 {
		t.Fatalf("daily_job_runs as system sees %d tenant rows: %v", all, err)
	}
	for _, q := range []string{
		`INSERT INTO consumer_inbox (consumer, event_id, workspace_id) VALUES ('c', gen_random_uuid(), '` + wsA.String() + `')`,
		`INSERT INTO daily_job_runs (job, day, workspace_id) VALUES ('j2', '2026-11-25', '` + wsA.String() + `')`,
	} {
		if _, err := sys.Exec(ctx, q); sqlState(err) != "42501" {
			t.Errorf("system role wrote a tenant row with %q: %v", q, err)
		}
	}
	if tag, err := sys.Exec(ctx, `UPDATE daily_job_runs SET ran_at = now()`); err != nil || tag.RowsAffected() != 0 {
		t.Errorf("system role updated tenant ledger rows: %v %v", tag, err)
	}
}

// B02 (U58) replaced by F00-U66: app.set_context returns (0, 0), the uncacheable "not loaded" value, only where no epoch row exists; the real pair is
// proved in epochs_dbtest_test.go. The caches never store or serve under a zero pair (authz TestInvalidateAndZeroPair, visibility TestZeroEpochsAreNeverCached).
// The stand-in guard of U58 (a test that failed when workspace_members appeared) becomes a second-source guard: the identity tables of F01 must not carry
// their own roles_epoch or authz_epoch column while set_context reads authz_epochs, or the two would drift.
func TestSetContextMissingRowsAreTheUncacheableZero(t *testing.T) {
	e := setup(t)
	ctx := context.Background()
	for _, u := range []string{"draqen_app", "draqen_worker"} {
		c := e.conn(t, u, "draqen")
		for i := 0; i < 3; i++ {
			var re, ae int64
			if err := c.QueryRow(ctx, `SELECT roles_epoch, authz_epoch FROM app.set_context($1, $2, 'internal', 'user')`, wsA, wsB).Scan(&re, &ae); err != nil || re != 0 || ae != 0 {
				t.Fatalf("%s call %d: epochs %d %d (%v); without an epoch row a positive value lets a revoked allow be cached", u, i, re, ae, err)
			}
		}
	}
	var n int
	if err := e.conn(t, "postgres", "draqen").QueryRow(ctx, `SELECT count(*) FROM pg_attribute a JOIN pg_class c ON c.oid = a.attrelid WHERE NOT a.attisdropped AND c.relnamespace = 'public'::regnamespace
	  AND ((c.relname = 'workspaces' AND a.attname = 'roles_epoch') OR (c.relname = 'workspace_members' AND a.attname = 'authz_epoch'))`).Scan(&n); err != nil || n != 0 {
		t.Fatalf("an identity table carries its own epoch column (%d, %v): set_context reads authz_epochs; move the source of truth in one change (F00-U66)", n, err)
	}
}
