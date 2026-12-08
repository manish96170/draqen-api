//go:build dbtest

package roles

import (
	"context"
	"testing"

	"github.com/google/uuid"
)

const insRun = `INSERT INTO purge_runs (id, workspace_id, target, mode, kind, status, cutoff_at) VALUES (` + idExpr + `, $1, $2, $3, $4, $5, now())`

// F00-U110: purge_runs is written by the system role only; the app role reads its own workspace and never an instance sweep.
func TestPurgeRunsAccess(t *testing.T) {
	e := setup(t)
	su := e.conn(t, "postgres", "draqen")
	for _, ws := range []any{wsA, wsB, nil} {
		if _, err := su.Exec(context.Background(), insRun, ws, "outbox", "execute", "age", "succeeded"); err != nil {
			t.Fatal(err)
		}
	}
	count := func(role, state string) int {
		tx, done := inRole(e, t, role, state)
		defer done()
		var n int
		if err := tx.QueryRow(context.Background(), `SELECT count(*) FROM purge_runs`).Scan(&n); err != nil {
			t.Fatal(err)
		}
		return n
	}
	if a, b, s := count("draqen_app", wsA.String()), count("draqen_app", wsB.String()), count("draqen_system", ""); a != 1 || b != 1 || s != 3 {
		t.Errorf("app A %d, app B %d, system %d; want 1, 1, 3", a, b, s)
	}
	if n := count("draqen_app", "empty"); n != 0 {
		t.Errorf("app without context sees %d", n)
	}
	app, done := inRole(e, t, "draqen_app", wsA.String())
	defer done()
	for _, q := range []string{insRun, `UPDATE purge_runs SET status = 'failed'`, `DELETE FROM purge_runs`} {
		args := []any(nil)
		if q == insRun {
			args = []any{wsA, "outbox", "execute", "age", "queued"}
		}
		if _, st := try(app, q, args...); st != "42501" {
			t.Errorf("app %q: %s", q, st)
		}
	}
	sys, done2 := inRole(e, t, "draqen_system", "")
	defer done2()
	for _, c := range []cfgTry{
		{"system run of a workspace", insRun, []any{wsA, "outbox", "execute", "age", "queued"}, 1, ""},
		{"system instance sweep", insRun, []any{nil, "outbox", "execute", "age", "queued"}, 1, ""},
		{"progress update", `UPDATE purge_runs SET status = 'running', rows_purged = 5, started_at = now() WHERE workspace_id = $1`, []any{wsA}, 1, ""},
		{"update of the target", `UPDATE purge_runs SET target = 'jobs'`, nil, 0, "42501"},
		{"update of the workspace", `UPDATE purge_runs SET workspace_id = $1`, []any{wsB}, 0, "42501"},
		{"delete", `DELETE FROM purge_runs`, nil, 0, "42501"},
	} {
		if n, st := try(sys, c.sql, c.args...); n != c.rows || st != c.state {
			t.Errorf("%s: %d %q, want %d %q", c.name, n, st, c.rows, c.state)
		}
	}
}

// F00-U110: value checks and the job foreign key of purge_runs, written as the system role.
func TestPurgeRunsChecks(t *testing.T) {
	e := setup(t)
	su := e.conn(t, "postgres", "draqen")
	var job uuid.UUID
	if err := su.QueryRow(context.Background(), `INSERT INTO jobs (id, workspace_id, queue, kind) VALUES (gen_random_uuid(), $1, 'jobs-bulk', 'event.dispatch') RETURNING id`, wsB).Scan(&job); err != nil {
		t.Fatal(err)
	}
	sys, done := inRole(e, t, "draqen_system", "")
	defer done()
	for _, c := range []cfgTry{
		{"estimate of a class", insRun, []any{wsA, "outbox", "estimate", "age", "queued"}, 1, ""},
		{"bad mode", insRun, []any{wsA, "outbox", "dry", "age", "queued"}, 0, "23514"},
		{"bad kind", insRun, []any{wsA, "outbox", "execute", "size", "queued"}, 0, "23514"},
		{"bad status", insRun, []any{wsA, "outbox", "execute", "age", "done"}, 0, "23514"},
		{"not_important of a partition class", insRun, []any{wsA, "outbox", "execute", "not_important", "queued"}, 0, "23514"},
		{"not_important of files", insRun, []any{wsA, "files", "estimate", "not_important", "queued"}, 1, ""},
		{"not_important instance sweep", insRun, []any{nil, "files", "estimate", "not_important", "queued"}, 0, "23514"},
		{"negative counter", `INSERT INTO purge_runs (id, workspace_id, target, mode, cutoff_at, rows_purged) VALUES (gen_random_uuid(), $1, 'outbox', 'execute', now(), -1)`, []any{wsA}, 0, "23514"},
		{"cursor not an object", `INSERT INTO purge_runs (id, workspace_id, target, mode, cutoff_at, cursor) VALUES (gen_random_uuid(), $1, 'outbox', 'execute', now(), '[]')`, []any{wsA}, 0, "23514"},
		{"finish before start", `INSERT INTO purge_runs (id, workspace_id, target, mode, cutoff_at, started_at, finished_at) VALUES (gen_random_uuid(), $1, 'outbox', 'execute', now(), now(), now() - interval '1 hour')`, []any{wsA}, 0, "23514"},
		{"job of another workspace", `INSERT INTO purge_runs (id, workspace_id, target, mode, cutoff_at, job_id) VALUES (gen_random_uuid(), $1, 'outbox', 'execute', now(), $2)`, []any{wsA, job}, 0, "23503"},
		{"job of the same workspace", `INSERT INTO purge_runs (id, workspace_id, target, mode, cutoff_at, job_id) VALUES (gen_random_uuid(), $1, 'outbox', 'execute', now(), $2)`, []any{wsB, job}, 1, ""},
	} {
		if n, st := try(sys, c.sql, c.args...); n != c.rows || st != c.state {
			t.Errorf("%s: %d %q, want %d %q", c.name, n, st, c.rows, c.state)
		}
	}
}
