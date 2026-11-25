//go:build dbtest

package roles

import (
	"context"
	"fmt"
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

const lagAlertInsert = `INSERT INTO outbox (id, created_at, workspace_id, sync_id, seq, type, entity_type, entity_id, ordering_key, topics, envelope, idempotency_key)
 VALUES (gen_random_uuid(), now(), %s, NULL, 0, '%s', 'system', gen_random_uuid(), 'k', '{events-config}', '{"lag_s": 700}', 'alert-%s')`

// The relay (PR #46) raises system.outbox_lag_alert as an instance event: system INSERT is allowed for exactly that, with no workspace.
func TestSystemMayInsertOnlyTheLagAlertIntoOutbox(t *testing.T) {
	e := setup(t)
	e.seed(t)
	ctx := context.Background()
	sys := e.conn(t, "draqen_system", "draqen")
	ins := func(ws, typ, key string) error {
		_, err := sys.Exec(ctx, sprintf(lagAlertInsert, ws, typ, key))
		return err
	}
	for _, g := range gucStates {
		resetGUC(t, sys)
		if _, err := sys.Exec(ctx, g.sql); err != nil {
			t.Fatal(err)
		}
		if err := ins("NULL", "system.outbox_lag_alert", "ok-"+g.name); err != nil {
			t.Errorf("GUC %s: the lag alert insert failed: %v", g.name, err)
		}
		for _, c := range [][3]string{
			{"'" + wsB.String() + "'", "system.outbox_lag_alert", "b"}, {"'" + wsA.String() + "'", "system.outbox_lag_alert", "a"},
			{"NULL", "issue.created", "t1"}, {"NULL", "system.something_else", "t2"},
		} {
			if err := ins(c[0], c[1], c[2]+"-"+g.name); sqlState(err) != "42501" {
				t.Errorf("GUC %s: system inserted %v: %v", g.name, c, err)
			}
		}
	}
	resetGUC(t, sys)
	if _, err := sys.Exec(ctx, `SELECT envelope FROM outbox`); sqlState(err) != "42501" {
		t.Errorf("INSERT of the envelope must not make it readable: %v", err)
	}
	if _, err := sys.Exec(ctx, `DELETE FROM outbox`); sqlState(err) != "42501" {
		t.Errorf("system role deleted outbox rows: %v", err)
	}
	if _, err := e.conn(t, "draqen_app", "draqen").Exec(ctx, sprintf(lagAlertInsert, "NULL", "system.outbox_lag_alert", "app")); err == nil {
		t.Error("the app role must not insert nil-workspace outbox rows")
	}
}

func sprintf(f string, a ...any) string { return fmt.Sprintf(f, a...) }

// Partitions have FORCE RLS and no policy of their own: direct access to a child is closed for the system role under every GUC state.
func TestSystemCannotUseChildPartitionsDirectly(t *testing.T) {
	e := setup(t)
	e.seed(t)
	ctx := context.Background()
	sys := e.conn(t, "draqen_system", "draqen")
	for _, g := range gucStates {
		resetGUC(t, sys)
		if _, err := sys.Exec(ctx, g.sql); err != nil {
			t.Fatal(err)
		}
		for _, child := range []string{"consumer_inbox_default", "consumer_inbox_2026_12_01"} {
			var n int
			if err := sys.QueryRow(ctx, `SELECT count(*) FROM `+child).Scan(&n); err != nil || n != 0 {
				t.Errorf("GUC %s: system reads %d rows of %s directly (%v)", g.name, n, child, err)
			}
			if _, err := sys.Exec(ctx, `INSERT INTO `+child+` (consumer, event_id, workspace_id, processed_at) VALUES ('x', gen_random_uuid(), `+"'"+wsB.String()+"'"+`, '2026-12-01 10:00+00')`); sqlState(err) != "42501" {
				t.Errorf("GUC %s: system inserted into %s directly: %v", g.name, child, err)
			}
		}
		var seen int
		if err := sys.QueryRow(ctx, `SELECT count(*) FROM outbox_default`).Scan(&seen); err != nil || seen != 0 {
			t.Errorf("GUC %s: system reads %d rows of outbox_default directly (%v)", g.name, seen, err)
		}
		for _, q := range []string{`DELETE FROM outbox_default`, `UPDATE outbox_default SET relayed_at = now()`} {
			tag, err := sys.Exec(ctx, q)
			if err != nil && sqlState(err) != "42501" {
				t.Errorf("GUC %s: %q: %v", g.name, q, err)
			}
			if err == nil && tag.RowsAffected() != 0 {
				t.Errorf("GUC %s: %q touched %d rows of a child directly", g.name, q, tag.RowsAffected())
			}
		}
	}
}
