//go:build dbtest

package roles

import (
	"context"
	"testing"

	"github.com/google/uuid"
	"github.com/jackc/pgx/v5"
)

type issueCount struct{ open, breached int }

func countsAs(e *env, t testing.TB, ctxWS, argWS uuid.UUID, ids []uuid.UUID) (map[uuid.UUID]issueCount, error) {
	t.Helper()
	c, err := pgx.Connect(context.Background(), e.dsn("draqen_worker", "draqen"))
	if err != nil {
		t.Fatal(err)
	}
	defer func() { _ = c.Close(context.Background()) }()
	tx, err := c.Begin(context.Background())
	if err != nil {
		t.Fatal(err)
	}
	defer func() { _ = tx.Rollback(context.Background()) }()
	if _, err := tx.Exec(context.Background(), `SELECT set_config('app.workspace_id', $1, true)`, ctxWS.String()); err != nil {
		t.Fatal(err)
	}
	rows, err := tx.Query(context.Background(), `SELECT r_customer, r_open, r_breached FROM customers.issue_counts($1, $2)`, argWS, ids)
	if err != nil {
		return nil, err
	}
	defer rows.Close()
	out := map[uuid.UUID]issueCount{}
	for rows.Next() {
		var id uuid.UUID
		var ic issueCount
		if err := rows.Scan(&id, &ic.open, &ic.breached); err != nil {
			return nil, err
		}
		out[id] = ic
	}
	return out, rows.Err()
}

func TestCustomersIssueCounts(t *testing.T) {
	e := setup(t)
	e.f14Fixture(t)
	su := e.conn(t, "postgres", "draqen")
	cu1, cu2 := idOf(wsA, "cu1"), idOf(wsA, "cu2")
	team, it, st := iq(wsA, "t1"), iq(wsA, "it1"), iq(wsA, "st1")
	sl := iq(wsA, "sl1")
	if _, err := su.Exec(context.Background(), `ALTER TABLE issues DISABLE TRIGGER USER`); err != nil {
		t.Fatal(err)
	}
	ins := func(n int, cat string, cust uuid.UUID, level any, sla string, deleted bool) {
		id := uuid.New()
		if _, err := su.Exec(context.Background(), `INSERT INTO issues (id, workspace_id, team_id, number, issue_type_id, title, status_id, status_category, sort_key, customer_id, security_level_id, deleted_at)
		  VALUES ($1, $2, $3, $4, $5, 't', $6, $7, 'k', $8, $9, CASE WHEN $10 THEN now() END)`, id, wsA, team, n, it, st, cat, cust, level, deleted); err != nil {
			t.Fatal(err)
		}
		if sla != "" {
			if _, err := su.Exec(context.Background(), `INSERT INTO issue_support (workspace_id, issue_id, team_id, sla_state) VALUES ($1, $2, $3, $4)`, wsA, id, team, sla); err != nil {
				t.Fatal(err)
			}
		}
	}
	ins(9001, "started", cu1, nil, "breached", false)
	ins(9002, "backlog", cu1, nil, "ok", false)
	ins(9003, "backlog", cu1, sl, "breached", false)
	ins(9004, "completed", cu1, nil, "breached", false)
	ins(9005, "canceled", cu1, nil, "breached", false)
	ins(9006, "started", cu1, nil, "breached", true)
	ins(9007, "triage", cu1, nil, "", false)
	got, err := countsAs(e, t, wsA, wsA, []uuid.UUID{cu1, cu2, uuid.New()})
	if err != nil {
		t.Fatal(err)
	}
	if got[cu1] != (issueCount{4, 2}) || got[cu2] != (issueCount{}) || len(got) != 3 {
		t.Errorf("counts: %+v", got)
	}
	if _, err := countsAs(e, t, wsA, wsB, []uuid.UUID{cu1}); sqlState(err) != "42501" {
		t.Errorf("other workspace: %v, want 42501", err)
	}
	if _, err := countsAs(e, t, wsA, wsA, make([]uuid.UUID, 501)); sqlState(err) != "22023" {
		t.Errorf("501 ids: %v, want 22023", err)
	}
	if _, err := e.conn(t, "draqen_worker", "draqen").Exec(context.Background(), `SELECT * FROM customers.issue_counts($1, '{}')`, wsA); sqlState(err) != "42501" {
		t.Errorf("no context: %v, want 42501", err)
	}
	for _, role := range []string{"draqen_app", "draqen_system"} {
		if _, err := e.conn(t, role, "draqen").Exec(context.Background(), `SELECT * FROM customers.issue_counts($1, '{}')`, wsA); sqlState(err) != "42501" {
			t.Errorf("%s: %v, want 42501", role, err)
		}
	}
}
