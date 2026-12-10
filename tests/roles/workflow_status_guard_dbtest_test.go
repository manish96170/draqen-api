//go:build dbtest

package roles

import (
	"context"
	"errors"
	"testing"

	"github.com/jackc/pgx/v5"
	"github.com/jackc/pgx/v5/pgconn"
)

// guardEnv is the issues fixture plus a second workflow wf2 with one status (x1) that is bound to no team and type, the top-level types it3 (enabled in t1 on wf1) and it4 (bound nowhere).
func guardEnv(t *testing.T) (*env, *pgx.Conn) {
	e := setup(t)
	e.issuesFixtureRows(t)
	su := e.conn(t, "postgres", "draqen")
	w := wsA.String()
	suExec(t, su, `INSERT INTO workflows (id, workspace_id, name_i18n, name_default) VALUES (md5('`+w+`wf2')::uuid, '`+w+`', '{}', 'Support')`)
	suExec(t, su, `INSERT INTO statuses (id, workspace_id, workflow_id, name_i18n, name_default, category, sort_key) VALUES (md5('`+w+`x1')::uuid, '`+w+`', md5('`+w+`wf2')::uuid, '{}', 'Open', 'started', 'a')`)
	for _, k := range []string{"it3", "it4"} {
		suExec(t, su, `INSERT INTO issue_types (id, workspace_id, key, name, plural_name) VALUES (md5('`+w+k+`')::uuid, '`+w+`', '`+k+`', '{"en": "T"}', '{"en": "Ts"}')`)
	}
	suExec(t, su, `INSERT INTO team_issue_types (workspace_id, team_id, issue_type_id, workflow_id) VALUES ('`+w+`', md5('`+w+`t1')::uuid, md5('`+w+`it3')::uuid, md5('`+w+`wf1')::uuid)`)
	return e, su
}

func suExec(t testing.TB, su *pgx.Conn, sql string) {
	t.Helper()
	if _, err := su.Exec(context.Background(), sql); err != nil {
		t.Fatalf("%s: %v", sql, err)
	}
}

// q is the quoted uuid of a fixture row of workspace A.
func gq(tag string) string { return "'" + iq(wsA, tag).String() + "'" }

// guardInsert inserts an issue of team and type in the status, as the context user, in a savepoint that is always rolled back unless keep is set.
func guardInsert(t testing.TB, tx pgx.Tx, num int, team, typ, status, category string, keep bool) error {
	t.Helper()
	ctx := context.Background()
	must(t, tx, `SAVEPOINT g`)
	_, err := tx.Exec(ctx, `INSERT INTO issues (id, workspace_id, team_id, number, issue_type_id, title, status_id, status_category, sort_key)
		VALUES (gen_random_uuid(), $1, `+team+`, $2, `+typ+`, 'T', `+status+`, '`+category+`', 'm')`, wsA, num)
	if err != nil || !keep {
		must(t, tx, `ROLLBACK TO SAVEPOINT g`)
	}
	return err
}

// notInWorkflow reports whether err is the guard error status_not_in_workflow.
func notInWorkflow(err error) bool {
	var pe *pgconn.PgError
	return errors.As(err, &pe) && pe.Code == "23514" && pe.Message == "status_not_in_workflow"
}

// guardUpdate runs an UPDATE of one issue in a savepoint and returns its error; the savepoint is rolled back on error.
func guardUpdate(t testing.TB, tx pgx.Tx, set string, id any) error {
	t.Helper()
	must(t, tx, `SAVEPOINT u`)
	_, err := tx.Exec(context.Background(), `UPDATE issues SET `+set+` WHERE id = $1`, id)
	if err != nil {
		must(t, tx, `ROLLBACK TO SAVEPOINT u`)
	}
	return err
}

// F06-01: issues_status_guard accepts a status of the workflow bound to (team, type) and rejects every other one with status_not_in_workflow.
func TestStatusGuardWorkflowCheck(t *testing.T) {
	e, su := guardEnv(t)
	tx, done := issTx(e, t, wsA, iq(wsA, "u1"), "internal")
	defer done()
	t1, t2, it1, it3 := gq("t1"), gq("t2"), gq("it1"), gq("it3")
	if err := guardInsert(t, tx, 401, t1, it1, gq("st1"), "backlog", false); err != nil {
		t.Fatalf("a status of the bound workflow: %v", err)
	}
	for _, c := range []struct{ name, team, typ, status string }{
		{"a status of another workflow", t1, it1, gq("x1")},
		{"a status that does not exist", t1, it1, "gen_random_uuid()"},
		{"a team without a binding for the type", t2, it1, gq("st1")},
		{"a type that is not bound in the team", t1, "gen_random_uuid()", gq("st1")},
	} {
		if err := guardInsert(t, tx, 402, c.team, c.typ, c.status, "started", false); !notInWorkflow(err) {
			t.Errorf("%s: %v", c.name, err)
		}
	}
	suExec(t, su, `UPDATE team_issue_types SET enabled = false WHERE team_id = `+t1+` AND issue_type_id = `+it3)
	if err := guardInsert(t, tx, 403, t1, it3, gq("st1"), "backlog", false); !notInWorkflow(err) {
		t.Errorf("a type disabled in the team: %v", err)
	}
	suExec(t, su, `UPDATE team_issue_types SET enabled = true WHERE team_id = `+t1+` AND issue_type_id = `+it3)
	if err := guardInsert(t, tx, 404, t1, it3, gq("st1"), "backlog", false); err != nil {
		t.Errorf("the type enabled again: %v", err)
	}
	suExec(t, su, `UPDATE statuses SET deleted_at = now() WHERE id = `+gq("st5"))
	if err := guardInsert(t, tx, 405, t1, it1, gq("st5"), "unstarted", false); !notInWorkflow(err) {
		t.Errorf("a soft deleted status: %v", err)
	}
	if err := guardInsert(t, tx, 406, t1, it1, gq("st2"), "started", false); err != nil {
		t.Errorf("a live status beside the deleted one: %v", err)
	}
}

// F06-01: a change of status, team or type is checked again; a change of other columns is not.
func TestStatusGuardRechecksOnMoves(t *testing.T) {
	e, su := guardEnv(t)
	tx, done := issTx(e, t, wsA, iq(wsA, "u1"), "internal")
	defer done()
	i := newIssue(t, tx, wsA, 410, "it1", "started", "", "")
	if err := guardUpdate(t, tx, `status_id = `+gq("x1"), i); !notInWorkflow(err) {
		t.Errorf("a move to a status of another workflow: %v", err)
	}
	if err := guardUpdate(t, tx, `status_id = `+gq("st3"), i); err != nil {
		t.Errorf("a move inside the workflow: %v", err)
	}
	if err := guardUpdate(t, tx, `team_id = `+gq("t2"), i); !notInWorkflow(err) {
		t.Errorf("a team move to a team without a binding: %v", err)
	}
	suExec(t, su, `INSERT INTO team_issue_types (workspace_id, team_id, issue_type_id, workflow_id) VALUES ('`+wsA.String()+`', `+gq("t2")+`, `+gq("it1")+`, `+gq("wf1")+`)`)
	if err := guardUpdate(t, tx, `team_id = `+gq("t2"), i); err != nil {
		t.Errorf("a team move to a team bound to the same workflow: %v", err)
	}
	suExec(t, su, `UPDATE team_issue_types SET workflow_id = `+gq("wf2")+` WHERE team_id = `+gq("t2")+` AND issue_type_id = `+gq("it1"))
	if err := guardUpdate(t, tx, `title = 'Renamed'`, i); err != nil {
		t.Errorf("an edit of the title is not checked against the new binding: %v", err)
	}
	if err := guardUpdate(t, tx, `issue_type_id = `+gq("it4"), i); !notInWorkflow(err) {
		t.Errorf("a type change to a type not bound in the team: %v", err)
	}
	if err := guardUpdate(t, tx, `status_id = `+gq("x1"), i); err != nil {
		t.Errorf("the team is now bound to the second workflow: %v", err)
	}
}

// F06-01: the guard takes the status row FOR KEY SHARE, so the final status-deletion transaction (FOR UPDATE) cannot run past an issue write.
func TestStatusGuardKeyShare(t *testing.T) {
	e, su := guardEnv(t)
	tx, done := issTx(e, t, wsA, iq(wsA, "u1"), "internal")
	defer done()
	if err := guardInsert(t, tx, 420, gq("t1"), gq("it1"), gq("st2"), "started", true); err != nil {
		t.Fatal(err)
	}
	_, err := su.Exec(context.Background(), `SELECT 1 FROM statuses WHERE id = `+gq("st2")+` FOR UPDATE NOWAIT`)
	if sqlState(err) != "55P03" {
		t.Errorf("FOR UPDATE on the status while an issue write is open: %q (%v), want 55P03", sqlState(err), err)
	}
	if _, err := su.Exec(context.Background(), `SELECT 1 FROM statuses WHERE id = `+gq("st3")+` FOR UPDATE NOWAIT`); err != nil {
		t.Errorf("another status is not locked: %v", err)
	}
}
