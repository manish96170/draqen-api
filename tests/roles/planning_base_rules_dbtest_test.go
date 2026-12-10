//go:build dbtest

package roles

import (
	"context"
	"strconv"
	"strings"
	"testing"
)

// F10-92: constraints and triggers of cycles, project dependencies and projects.
func TestPlanningBaseRelationRules(t *testing.T) {
	e := setup(t)
	e.planFixture(t)
	ctx := context.Background()
	su := e.conn(t, "postgres", "draqen")
	ws := wsA
	exec := func(q string) error { _, err := su.Exec(ctx, strings.ReplaceAll(q, ":WS:", ws.String())); return err }
	// two cycles of a team may not overlap (cycle plus cooldown), a later one may; a deleted one does not count
	expectRefused(t, "overlapping cycle", exec(`INSERT INTO cycles (id, workspace_id, team_id, number, starts_at, ends_at, cooldown_ends_at) VALUES (gen_random_uuid(), ':WS:', md5(':WS:' || 't1')::uuid, 2, '2030-01-14', '2030-01-28', '2030-01-29')`), "23P01")
	if err := exec(`INSERT INTO cycles (id, workspace_id, team_id, number, starts_at, ends_at, cooldown_ends_at) VALUES (gen_random_uuid(), ':WS:', md5(':WS:' || 't1')::uuid, 3, '2030-01-15', '2030-01-28', '2030-01-29')`); err != nil {
		t.Errorf("adjacent cycle: %v", err)
	}
	expectRefused(t, "same number", exec(`INSERT INTO cycles (id, workspace_id, team_id, number, starts_at, ends_at, cooldown_ends_at) VALUES (gen_random_uuid(), ':WS:', md5(':WS:' || 't1')::uuid, 1, '2031-01-15', '2031-01-28', '2031-01-29')`), "23505")
	expectRefused(t, "cycle ends before it starts", exec(`INSERT INTO cycles (id, workspace_id, team_id, number, starts_at, ends_at, cooldown_ends_at) VALUES (gen_random_uuid(), ':WS:', md5(':WS:' || 't1')::uuid, 9, '2032-01-15', '2032-01-10', '2032-01-29')`), "23514")
	// the project dependency graph stays acyclic
	dep := func(a, b string) error {
		return exec(`INSERT INTO project_dependencies (id, workspace_id, blocker_project_id, blocked_project_id) VALUES (gen_random_uuid(), ':WS:', md5(':WS:' || '` + a + `')::uuid, md5(':WS:' || '` + b + `')::uuid)`)
	}
	if err := dep("pa", "pb"); err != nil {
		t.Fatal(err)
	}
	if err := dep("pb", "pc"); err != nil {
		t.Fatal(err)
	}
	expectRefused(t, "dependency cycle", dep("pc", "pa"), "23514")
	expectRefused(t, "self dependency", dep("pa", "pa"), "23514")
	expectRefused(t, "duplicate dependency", dep("pa", "pb"), "23505")
	// project checks
	expectRefused(t, "bad slug", exec(`INSERT INTO projects (id, workspace_id, name, slug, status_id, sort_key) VALUES (gen_random_uuid(), ':WS:', 'x', 'Bad Slug', gen_random_uuid(), 'a')`), "23514")
	expectRefused(t, "target before start", exec(`INSERT INTO projects (id, workspace_id, name, slug, status_id, sort_key, start_date, target_date) VALUES (gen_random_uuid(), ':WS:', 'x', 'proj-x', gen_random_uuid(), 'a', '2030-02-01', '2030-01-01')`), "23514")
	expectRefused(t, "duplicate name", exec(`INSERT INTO projects (id, workspace_id, name, slug, status_id, sort_key) VALUES (gen_random_uuid(), ':WS:', 'a', 'proj-y', gen_random_uuid(), 'a')`), "23505")
	expectRefused(t, "priority out of range", exec(`UPDATE projects SET priority = 5 WHERE id = md5(':WS:' || 'pa')::uuid`), "23514")
	if n := column(t, e, `SELECT priority_sort::text FROM projects WHERE id = md5($1 || 'pa')::uuid`, ws.String()); len(n) != 1 || n[0] != "5" {
		t.Errorf("priority_sort of an unprioritised project: %v", n)
	}
	// issues point at projects through the deferred keys; a deleted project nulls the column only
	if err := exec(`INSERT INTO projects (id, workspace_id, name, slug, status_id, sort_key) VALUES (md5(':WS:' || 'pd')::uuid, ':WS:', 'D', 'proj-d', gen_random_uuid(), 'd');
	  UPDATE issues SET project_id = md5(':WS:' || 'pd')::uuid WHERE id = md5(':WS:' || 'is1')::uuid`); err != nil {
		t.Fatal(err)
	}
	expectRefused(t, "issue to a project of another workspace", exec(`UPDATE issues SET project_id = md5('`+wsB.String()+`' || 'pa')::uuid WHERE id = md5(':WS:' || 'is1')::uuid`), "23503")
	if err := exec(`DELETE FROM projects WHERE id = md5(':WS:' || 'pd')::uuid`); err != nil {
		t.Fatal(err)
	}
	if n := column(t, e, `SELECT workspace_id::text FROM issues WHERE id = md5($1 || 'is1')::uuid AND project_id IS NULL`, ws.String()); len(n) != 1 || n[0] != ws.String() {
		t.Errorf("the issue lost its workspace or its project stayed: %v", n)
	}
}
func itoa(i int) string { return strconv.Itoa(i) }
