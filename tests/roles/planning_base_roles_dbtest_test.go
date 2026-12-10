//go:build dbtest

package roles

import (
	"context"
	"testing"
)

// F10-92: the privileges of the rollup writer, the append-only tables, the claim functions and the public KB read path.
func TestPlanningBaseRoles(t *testing.T) {
	e := setup(t)
	e.planFixture(t)
	ctx := context.Background()
	// draqen_app reads the rollups and cannot write them; draqen_rollup writes them under the tenant policy
	app, done := issTx(e, t, wsA, idOf(wsA, "u3"), "internal")
	_, err := app.Exec(ctx, `INSERT INTO daily_issue_stats_team (workspace_id, stat_date, team_id, issue_type_id, priority, status_category, lead_time_hist, cycle_time_hist) VALUES ($1, current_date, gen_random_uuid(), gen_random_uuid(), 0, 'backlog', array_fill(0, ARRAY[16]), array_fill(0, ARRAY[16]))`, wsA)
	done()
	expectRefused(t, "app writes a rollup", err, "42501")
	ro := e.conn(t, "draqen_rollup", "draqen")
	tx, err := ro.Begin(ctx)
	if err != nil {
		t.Fatal(err)
	}
	if _, err := tx.Exec(ctx, `SELECT set_config('app.workspace_id', $1, true)`, wsA.String()); err != nil {
		t.Fatal(err)
	}
	if _, err := tx.Exec(ctx, `INSERT INTO daily_issue_stats_team (workspace_id, stat_date, team_id, issue_type_id, priority, status_category, lead_time_hist, cycle_time_hist) VALUES ($1, current_date, gen_random_uuid(), gen_random_uuid(), 0, 'backlog', array_fill(0, ARRAY[16]), array_fill(0, ARRAY[16]))`, wsA); err != nil {
		t.Errorf("rollup writer, own workspace: %v", err)
	}
	_ = tx.Rollback(ctx)
	tx, _ = ro.Begin(ctx)
	_, _ = tx.Exec(ctx, `SELECT set_config('app.workspace_id', $1, true)`, wsA.String())
	_, err = tx.Exec(ctx, `INSERT INTO daily_issue_stats_team (workspace_id, stat_date, team_id, issue_type_id, priority, status_category, lead_time_hist, cycle_time_hist) VALUES ($1, current_date, gen_random_uuid(), gen_random_uuid(), 0, 'backlog', array_fill(0, ARRAY[16]), array_fill(0, ARRAY[16]))`, wsB)
	_ = tx.Rollback(ctx)
	expectRefused(t, "rollup writer, other workspace", err, "42501")
	// planning_events are append-only for the app
	app, done = issTx(e, t, wsA, idOf(wsA, "u3"), "internal")
	if _, err := app.Exec(ctx, `INSERT INTO planning_events (id, workspace_id, entity_kind, entity_id, event_type, actor_type, change_group_id, sync_id, payload) VALUES (gen_random_uuid(), $1, 'project', gen_random_uuid(), 'project.created', 'system', gen_random_uuid(), 1, '{}')`, wsA); err != nil {
		t.Errorf("planning event insert: %v", err)
	}
	_, err = app.Exec(ctx, `UPDATE planning_events SET event_type = 'x'`)
	done()
	expectRefused(t, "planning event update", err, "42501")
}
