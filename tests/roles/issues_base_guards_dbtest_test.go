//go:build dbtest

package roles

import (
	"context"
	"testing"

	"github.com/google/uuid"
)

// val runs a query that returns one value as text.
func TestIssuesParentGuard(t *testing.T) {
	e := setup(t)
	e.issuesFixtureRows(t)
	tx, done := issTx(e, t, wsA, iq(wsA, "u1"), "internal")
	defer done()
	ins := func(num int, typ string, parent any, team string) string {
		_, st := try(tx, `INSERT INTO issues (id, workspace_id, team_id, number, issue_type_id, title, status_id, status_category, sort_key, parent_id) VALUES (gen_random_uuid(), $1, $2, $3, $4, 'c', $5, 'backlog', 'k', $6)`,
			wsA, iq(wsA, team), num, iq(wsA, typ), iq(wsA, "st1"), parent)
		return st
	}
	is1 := iq(wsA, "is1")
	if got := val(t, tx, `SELECT depth::text FROM issues WHERE id = $1`, iq(wsA, "is2")); got != "1" {
		t.Errorf("depth of the fixture child: %s", got)
	}
	if st := ins(200, "it2", is1, "t1"); st != "" {
		t.Errorf("a sub-issue under a bug: %q", st)
	}
	if st := ins(201, "it1", is1, "t1"); st != "23514" {
		t.Errorf("a bug under a bug has no rule: %q", st)
	}
	if st := ins(202, "it2", nil, "t1"); st != "23514" {
		t.Errorf("a sub-issue type without a parent: %q", st)
	}
	if st := ins(203, "it2", is1, "t2"); st != "23514" {
		t.Errorf("a parent of another team: %q", st)
	}
	if st := ins(204, "it2", uuid.New(), "t1"); st != "23503" {
		t.Errorf("a missing parent: %q", st)
	}
	// a cycle: is1 under its own child
	must(t, tx, `INSERT INTO issue_type_rules (workspace_id, parent_type_id, child_type_id) VALUES ($1, $2, $2), ($1, $3, $3)`, wsA, iq(wsA, "it2"), iq(wsA, "it1"))
	if _, st := try(tx, `UPDATE issues SET parent_id = $2 WHERE id = $1`, is1, iq(wsA, "is2")); st != "23514" {
		t.Errorf("parent cycle: %q", st)
	}
}

func TestIssuesDepthAndChildCounters(t *testing.T) {
	e := setup(t)
	e.issuesFixtureRows(t)
	tx, done := issTx(e, t, wsA, iq(wsA, "u1"), "internal")
	defer done()
	is1 := iq(wsA, "is1")
	ins := func(num int, typ string, parent any, team string) string {
		_, st := try(tx, `INSERT INTO issues (id, workspace_id, team_id, number, issue_type_id, title, status_id, status_category, sort_key, parent_id) VALUES (gen_random_uuid(), $1, $2, $3, $4, 'c', $5, 'backlog', 'k', $6)`,
			wsA, iq(wsA, team), num, iq(wsA, typ), iq(wsA, "st1"), parent)
		return st
	}
	must(t, tx, `INSERT INTO issue_type_rules (workspace_id, parent_type_id, child_type_id) VALUES ($1, $2, $2)`, wsA, iq(wsA, "it2"))
	// depth: the default cap of 5 (the fixture child is at depth 1)
	parent := iq(wsA, "is2")
	for d := 2; d <= 5; d++ {
		id := uuid.New()
		must(t, tx, `INSERT INTO issues (id, workspace_id, team_id, number, issue_type_id, title, status_id, status_category, sort_key, parent_id) VALUES ($1, $2, $3, $4, $5, 'd', $6, 'backlog', 'k', $7)`,
			id, wsA, iq(wsA, "t1"), 300+d, iq(wsA, "it2"), iq(wsA, "st1"), parent)
		parent = id
	}
	if st := ins(399, "it2", parent, "t1"); st != "23514" {
		t.Errorf("depth 6 over the default cap of 5: %q", st)
	}
	if _, err := e.conn(t, "postgres", "draqen").Exec(context.Background(), `INSERT INTO setting_defs (key, category, value_type, json_schema, default_value, scopes, lockable) VALUES ('issues.max_sub_issue_depth', 'issues', 'int', '{"type":"integer"}', '5', '{workspace}', true) ON CONFLICT DO NOTHING`); err != nil {
		t.Fatal(err)
	}
	must(t, tx, `INSERT INTO settings (workspace_id, scope_type, scope_id, key, value) VALUES ($1, 'workspace', $1, 'issues.max_sub_issue_depth', '7')`, wsA)
	if st := ins(398, "it2", parent, "t1"); st != "" {
		t.Errorf("depth 6 under the workspace setting 7: %q", st)
	}
	// the child counters of the parent
	if got := val(t, tx, `SELECT child_count::text || '/' || child_done_count FROM issue_stats WHERE issue_id = $1`, is1); got != "1/0" {
		t.Errorf("child counters of the fixture parent: %s", got)
	}
	must(t, tx, `UPDATE issues SET status_category = 'completed' WHERE id = $1`, iq(wsA, "is2"))
	if got := val(t, tx, `SELECT child_count::text || '/' || child_done_count FROM issue_stats WHERE issue_id = $1`, is1); got != "1/1" {
		t.Errorf("a completed child: %s", got)
	}
	must(t, tx, `UPDATE issues SET status_category = 'canceled' WHERE id = $1`, iq(wsA, "is2"))
	if got := val(t, tx, `SELECT child_count::text || '/' || child_done_count FROM issue_stats WHERE issue_id = $1`, is1); got != "0/0" {
		t.Errorf("a canceled child leaves child_count: %s", got)
	}
}

func TestIssuesAssigneeAndChildGuards(t *testing.T) {
	e := setup(t)
	e.issuesFixtureRows(t)
	tx, done := issTx(e, t, wsA, iq(wsA, "u1"), "internal")
	defer done()
	is1, u1, u3 := iq(wsA, "is1"), iq(wsA, "u1"), iq(wsA, "u3")
	// the fixture assignee u3 is the primary and the mirror; a second assignee is not primary; removing the primary promotes the oldest
	if got := val(t, tx, `SELECT is_primary::text FROM issue_assignees WHERE issue_id = $1 AND user_id = $2`, is1, u3); got != "true" {
		t.Errorf("first assignee primary: %s", got)
	}
	must(t, tx, `INSERT INTO issue_assignees (workspace_id, issue_id, user_id) VALUES ($1, $2, $3)`, wsA, is1, u1)
	if got := val(t, tx, `SELECT is_primary::text FROM issue_assignees WHERE issue_id = $1 AND user_id = $2`, is1, u1); got != "false" {
		t.Errorf("second assignee: %s", got)
	}
	if _, st := try(tx, `UPDATE issue_assignees SET is_primary = true WHERE issue_id = $1 AND user_id = $2`, is1, u1); st != "23505" {
		t.Errorf("two primaries: %q", st)
	}
	must(t, tx, `DELETE FROM issue_assignees WHERE issue_id = $1 AND user_id = $2`, is1, u3)
	if got := val(t, tx, `SELECT ((SELECT user_id FROM issue_assignees WHERE issue_id = $1 AND is_primary) = $2::uuid)::text || '/' || (assignee_id = $2::uuid)::text FROM issues WHERE id = $1`, is1, u1.String()); got != "true/true" {
		t.Errorf("promotion and mirror: %s", got)
	}
	must(t, tx, `DELETE FROM issue_assignees WHERE issue_id = $1`, is1)
	if got := val(t, tx, `SELECT coalesce(assignee_id::text, 'null') FROM issues WHERE id = $1`, is1); got != "null" {
		t.Errorf("mirror after the last removal: %s", got)
	}
	// the deferred check: assignees without a primary cannot commit
	must(t, tx, `INSERT INTO issue_assignees (workspace_id, issue_id, user_id) VALUES ($1, $2, $3)`, wsA, is1, u1)
	must(t, tx, `SET CONSTRAINTS ALL IMMEDIATE`)
	if _, st := try(tx, `UPDATE issue_assignees SET is_primary = false WHERE issue_id = $1`, is1); st != "23514" {
		t.Errorf("an assignee set without a primary: %q", st)
	}
}

func TestIssuesLabelAndComponentGuards(t *testing.T) {
	e := setup(t)
	e.issuesFixtureRows(t)
	tx, done := issTx(e, t, wsA, iq(wsA, "u1"), "internal")
	defer done()
	// labels: a group label cannot be applied, another team's label and an archived label are refused (an import row may use an archived one)
	l1, l2 := iq(wsA, "l1"), iq(wsA, "l2")
	if _, st := try(tx, `INSERT INTO issue_labels (workspace_id, issue_id, label_id) VALUES ($1, $2, $3)`, wsA, iq(wsA, "is3"), l2); st != "23514" {
		t.Errorf("a group label: %q", st)
	}
	teamLabel := uuid.New()
	must(t, tx, `INSERT INTO labels (id, workspace_id, team_id, name) VALUES ($1, $2, $3, 'ops only')`, teamLabel, wsA, iq(wsA, "t2"))
	if _, st := try(tx, `INSERT INTO issue_labels (workspace_id, issue_id, label_id) VALUES ($1, $2, $3)`, wsA, iq(wsA, "is3"), teamLabel); st != "23514" {
		t.Errorf("a label of another team: %q", st)
	}
	must(t, tx, `UPDATE labels SET archived_at = now() WHERE id = $1`, l1)
	if _, st := try(tx, `INSERT INTO issue_labels (workspace_id, issue_id, label_id) VALUES ($1, $2, $3)`, wsA, iq(wsA, "is3"), l1); st != "23514" {
		t.Errorf("an archived label: %q", st)
	}
	if n, st := try(tx, `INSERT INTO issue_labels (workspace_id, issue_id, label_id, created_by_type) VALUES ($1, $2, $3, 'import')`, wsA, iq(wsA, "is3"), l1); n != 1 {
		t.Errorf("an import row with an archived label: %d %q", n, st)
	}
	// label tree: a child needs a group parent, a group has no parent
	if _, st := try(tx, `INSERT INTO labels (id, workspace_id, name, parent_label_id) VALUES (gen_random_uuid(), $1, 'child', $2)`, wsA, iq(wsA, "l1")); st != "23514" {
		t.Errorf("a parent that is not a group: %q", st)
	}
	if n, st := try(tx, `INSERT INTO labels (id, workspace_id, name, parent_label_id) VALUES (gen_random_uuid(), $1, 'child', $2)`, wsA, l2); n != 1 {
		t.Errorf("a child of a group label: %d %q", n, st)
	}
	if _, st := try(tx, `INSERT INTO labels (id, workspace_id, name, is_group, parent_label_id) VALUES (gen_random_uuid(), $1, 'g2', true, $2)`, wsA, l2); st != "23514" {
		t.Errorf("a group below a group: %q", st)
	}
	// components follow the team of the issue
	otherTeam := uuid.New()
	must(t, tx, `INSERT INTO components (id, workspace_id, team_id, name) VALUES ($1, $2, $3, 'ops')`, otherTeam, wsA, iq(wsA, "t2"))
	if _, st := try(tx, `INSERT INTO issue_components (workspace_id, issue_id, component_id) VALUES ($1, $2, $3)`, wsA, iq(wsA, "is3"), otherTeam); st != "23514" {
		t.Errorf("a component of another team: %q", st)
	}
}
