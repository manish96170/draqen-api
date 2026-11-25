//go:build dbtest

package roles

import (
	"context"
	"testing"

	"github.com/jackc/pgx/v5"
)

// guc states a hostile system session can be in; the context GUC is forgeable (01 3.0.1), so no system privilege may depend on it.
var gucStates = []struct{ name, sql string }{
	{"unset", `SELECT 1`},
	{"empty", `SELECT set_config('app.workspace_id', '', false)`},
	{"workspace A", `SELECT set_config('app.workspace_id', '` + "00000000-0000-0000-0000-00000000000a" + `', false)`},
	{"workspace B", `SELECT set_config('app.workspace_id', '` + "00000000-0000-0000-0000-00000000000b" + `', false)`},
}

func resetGUC(t *testing.T, c *pgx.Conn) {
	t.Helper()
	if _, err := c.Exec(context.Background(), `RESET app.workspace_id`); err != nil {
		t.Fatal(err)
	}
}

// R2-B01 and R2-B02: whatever the context GUC says, the system role neither reads nor writes tenant rows of consumer_inbox, daily_job_runs, and
// inserts nothing into jobs or outbox for a workspace.
func TestSystemRowsAreNilOnlyUnderEveryGUCState(t *testing.T) {
	e := setup(t)
	e.seed(t)
	ctx := context.Background()
	sys := e.conn(t, "draqen_system", "draqen")
	for _, g := range gucStates {
		resetGUC(t, sys)
		if _, err := sys.Exec(ctx, g.sql); err != nil {
			t.Fatal(err)
		}
		for _, tbl := range []string{"consumer_inbox", "daily_job_runs"} {
			for _, ws := range []string{wsA.String(), wsB.String()} {
				var n int
				if err := sys.QueryRow(ctx, `SELECT count(*) FROM `+tbl+` WHERE workspace_id = $1`, ws).Scan(&n); err != nil || n != 0 {
					t.Errorf("GUC %s: system reads %d tenant rows of %s (%v)", g.name, n, tbl, err)
				}
			}
		}
		for _, q := range []string{
			`INSERT INTO consumer_inbox (consumer, event_id, workspace_id) VALUES ('forge', gen_random_uuid(), '` + wsB.String() + `')`,
			`INSERT INTO daily_job_runs (job, day, workspace_id) VALUES ('forge', '2026-11-26', '` + wsB.String() + `')`,
			`INSERT INTO jobs (id, workspace_id, queue, kind, payload) VALUES (gen_random_uuid(), '` + wsB.String() + `', 'jobs-bulk', 'event.dispatch', '{"reviewer":"injected"}')`,
			`INSERT INTO jobs (id, workspace_id, queue, kind) VALUES (gen_random_uuid(), '` + wsA.String() + `', 'jobs-bulk', 'event.dispatch')`,
			`INSERT INTO outbox (id, created_at, workspace_id, seq, type, entity_type, entity_id, ordering_key, topics, envelope, idempotency_key) VALUES (gen_random_uuid(), now(), '` + wsB.String() + `', 0, 'system.outbox_lag_alert', 'system', gen_random_uuid(), 'k', '{}', '{}', 'k-forge')`,
		} {
			if _, err := sys.Exec(ctx, q); sqlState(err) != "42501" {
				t.Errorf("GUC %s: system role wrote a tenant row with %q: %v", g.name, q, err)
			}
		}
		if tag, err := sys.Exec(ctx, `UPDATE daily_job_runs SET ran_at = now()`); err != nil || tag.RowsAffected() != 0 {
			t.Errorf("GUC %s: system updated %d ledger rows: %v", g.name, tag.RowsAffected(), err)
		}
		for _, q := range []string{`UPDATE jobs SET workspace_id = NULL`, `UPDATE jobs SET workspace_id = '` + wsB.String() + `' WHERE workspace_id IS NULL`, `UPDATE outbox SET workspace_id = NULL`} {
			if _, err := sys.Exec(ctx, q); sqlState(err) != "42501" {
				t.Errorf("GUC %s: system changed workspace_id with %q: %v", g.name, q, err)
			}
		}
		var n int
		if tag, err := sys.Exec(ctx, `UPDATE jobs SET state = state`); err != nil || tag.RowsAffected() < 2 {
			t.Errorf("GUC %s: the claim path must still reach every tenant row: %v %v", g.name, tag, err)
		}
		_ = n
	}
	resetGUC(t, sys)
	for _, q := range []string{
		`INSERT INTO jobs (id, queue, kind) VALUES (gen_random_uuid(), 'jobs-bulk', 'system.daily')`,
		`INSERT INTO consumer_inbox (consumer, event_id, workspace_id) VALUES ('sys', gen_random_uuid(), NULL)`,
		`INSERT INTO daily_job_runs (job, day) VALUES ('nil', '2026-11-26')`,
	} {
		if _, err := sys.Exec(ctx, q); err != nil {
			t.Errorf("the legitimate nil-workspace write %q failed: %v", q, err)
		}
	}
}
