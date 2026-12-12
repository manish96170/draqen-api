//go:build dbtest

package roles

import "testing"

// F06-01 follow-up: cycle_completion_items.prev_status_id is a validated, tenant bound key to statuses; null stays allowed.
func TestCycleCompletionItemPrevStatusKey(t *testing.T) {
	e := setup(t)
	e.planFixture(t)
	su := e.conn(t, "postgres", "draqen")
	if n := column(t, e, `SELECT 'x' FROM pg_constraint WHERE conrelid = 'cycle_completion_items'::regclass AND conname = 'fk_cycle_completion_items_prev_status_id' AND contype = 'f' AND convalidated
	  AND confrelid = 'statuses'::regclass AND confdeltype = 'r' AND array_length(conkey, 1) = 2`); len(n) != 1 {
		t.Fatal("the foreign key is missing, not validated or not composite")
	}
	if n := column(t, e, `SELECT 'x' FROM pg_index WHERE indexrelid = 'ix_cycle_completion_items_prev_status_id'::regclass AND indpred IS NOT NULL`); len(n) != 1 {
		t.Error("the supporting index is missing")
	}
	w := "'" + wsA.String() + "'"
	item := func(issue, status string) string {
		return `INSERT INTO cycle_completion_items (workspace_id, completion_id, issue_id, action, from_cycle_id, prev_status_id) VALUES (` + w + `, ` + wq("kc1") + `, ` + wq(issue) + `, 'keep', ` + wq("cy1") + `, ` + status + `)`
	}
	runIdTries(t, su, []idTry{
		{"completion", `INSERT INTO cycle_completions (id, workspace_id, cycle_id, mode, summary, undo_until) VALUES (` + wq("kc1") + `, ` + w + `, ` + wq("cy1") + `, 'manual', '{}', now() + interval '1 day')`, ""},
		{"status of another workspace", item("is1", wsB_("st1")), "23503"},
		{"unknown status", item("is1", "gen_random_uuid()"), "23503"},
		{"status of the workspace", item("is1", wq("st1")), ""},
		{"a spare status", `INSERT INTO statuses (id, workspace_id, workflow_id, name_i18n, name_default, category, sort_key) VALUES (` + wq("sp1") + `, ` + w + `, ` + wq("wf1") + `, '{}', 'Spare', 'started', 'z')`, ""},
		{"item on the spare status", `UPDATE cycle_completion_items SET prev_status_id = ` + wq("sp1"), ""},
		{"a status that an item points to cannot be deleted", `DELETE FROM statuses WHERE id = ` + wq("sp1"), "23503"},
		{"no previous status", `UPDATE cycle_completion_items SET prev_status_id = NULL`, ""},
		{"the unused status can go", `DELETE FROM statuses WHERE id = ` + wq("sp1"), ""},
	})
}
