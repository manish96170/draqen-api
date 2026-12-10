//go:build dbtest

package roles

import "testing"

// wq is the SQL id of a fixture row of workspace A.
func wq(tag string) string { return wsA_(tag) }

// wsB_ is the SQL id of a fixture row of workspace B.
func wsB_(tag string) string { return "md5('" + wsB.String() + tag + "')::uuid" }

func newStatus(wf, name, cat, extra, vals string) string {
	return `INSERT INTO statuses (id, workspace_id, workflow_id, name_i18n, name_default, category, sort_key` + extra + `) VALUES (gen_random_uuid(), '` + wsA.String() + `', ` + wf + `, '{}', '` + name + `', '` + cat + `', 'z'` + vals + `)`
}

func newWorkflow(name, extra, vals string) string {
	return `INSERT INTO workflows (id, workspace_id, name_i18n, name_default` + extra + `) VALUES (gen_random_uuid(), '` + wsA.String() + `', '{}', '` + name + `'` + vals + `)`
}

// F06-01: checks, unique keys and the one default status of workflows and statuses (3.1, 3.2).
func TestWorkflowStatusRules(t *testing.T) {
	e := setup(t)
	e.configFixtureRows(t)
	su := e.conn(t, "postgres", "draqen")
	wf := wq("wf1")
	runIdTries(t, su, []idTry{
		{"workflow name twice, other case", newWorkflow("SOFTWARE", "", ""), "23505"},
		{"workflow name of another workspace is free", `INSERT INTO workflows (id, workspace_id, name_i18n, name_default) VALUES (gen_random_uuid(), '` + wsB.String() + `', '{}', 'Fresh')`, ""},
		{"workflow seed key twice", newWorkflow("Other", ", seed_key", ", 'software'"), "23505"},
		{"workflow name must not be blank", newWorkflow("  ", "", ""), "23514"},
		{"workflow names are objects", `UPDATE workflows SET name_i18n = '[]'`, "23514"},
		{"workflow cloned from itself", `UPDATE workflows SET cloned_from_workflow_id = id`, "23514"},
		{"workflow cloned from a workflow of another workspace", newWorkflow("Clone", ", cloned_from_workflow_id", ", "+wsB_("wf1")), "23503"},
		{"workflow cloned from its sibling", newWorkflow("Clone", ", cloned_from_workflow_id", ", "+wf), ""},
		{"archiving frees the name", `UPDATE workflows SET archived_at = now() WHERE name_default = 'Clone'`, ""},
		{"the freed name is taken again", newWorkflow("Clone", "", ""), ""},
		{"status category", newStatus(wf, "X", "done", "", ""), "23514"},
		{"status colour", newStatus(wf, "X", "started", ", color", ", 'red'"), "23514"},
		{"status name twice, other case", newStatus(wf, "backlog", "started", "", ""), "23505"},
		{"status of a workflow of another workspace", newStatus(wsB_("wf1"), "X", "started", "", ""), "23503"},
		{"status system key", newStatus(wf, "X", "canceled", ", system_key", ", 'other'"), "23514"},
		{"duplicate target must be canceled", newStatus(wf, "X", "started", ", system_key", ", 'duplicate'"), "23514"},
		{"duplicate target", newStatus(wf, "Duplicate", "canceled", ", system_key", ", 'duplicate'"), ""},
		{"duplicate target flag is generated", `SELECT 1/(SELECT count(*)::int FROM statuses WHERE is_duplicate_target AND name_default = 'Duplicate')`, ""},
		{"second duplicate target", newStatus(wf, "Duplicate 2", "canceled", ", system_key", ", 'duplicate'"), "23505"},
		{"default status must be an entry category", newStatus(wf, "X", "started", ", is_default", ", true"), "23514"},
		{"a second default status (deferred, checked at once)", newStatus(wf, "Entry", "backlog", ", is_default", ", true") + `; SET CONSTRAINTS ALL IMMEDIATE`, "23P01"},
		{"swapping the default inside one transaction", `UPDATE statuses SET is_default = false WHERE id = ` + wq("st1") + `; ` + newStatus(wf, "Entry 2", "unstarted", ", is_default", ", true"), ""},
		{"a soft deleted default does not count", `UPDATE statuses SET deleted_at = now() WHERE name_default = 'Entry 2'; ` + newStatus(wf, "Entry 3", "backlog", ", is_default", ", true") + `; SET CONSTRAINTS ALL IMMEDIATE`, ""},
		{"status seed key twice in a workspace", newStatus(wf, "S1", "started", ", seed_key", ", 'k'") + `; ` + newStatus(wq("wf1"), "S2", "started", ", seed_key", ", 'k'"), "23505"},
	})
}

// F06-01: at most 30 live statuses per workflow; a soft deleted status leaves the count and cannot come back over the limit.
func TestWorkflowStatusCap(t *testing.T) {
	e := setup(t)
	e.configFixtureRows(t)
	su := e.conn(t, "postgres", "draqen")
	runIdTries(t, su, []idTry{
		{"a new workflow", newWorkflow("Big", "", ""), ""},
		{"30 live statuses", `INSERT INTO statuses (id, workspace_id, workflow_id, name_i18n, name_default, category, sort_key)
			SELECT gen_random_uuid(), '` + wsA.String() + `', w.id, '{}', 's' || g, 'started', 'k' || g FROM generate_series(1, 30) g, workflows w WHERE w.name_default = 'Big'`, ""},
		{"the 31st live status", `INSERT INTO statuses (id, workspace_id, workflow_id, name_i18n, name_default, category, sort_key) SELECT gen_random_uuid(), '` + wsA.String() + `', id, '{}', 'over', 'started', 'o' FROM workflows WHERE name_default = 'Big'`, "23514"},
		{"a soft deleted status is no live status", `INSERT INTO statuses (id, workspace_id, workflow_id, name_i18n, name_default, category, sort_key, deleted_at) SELECT gen_random_uuid(), '` + wsA.String() + `', id, '{}', 'gone', 'started', 'g', now() FROM workflows WHERE name_default = 'Big'`, ""},
		{"restoring it would be the 31st", `UPDATE statuses SET deleted_at = NULL WHERE name_default = 'gone'`, "23514"},
		{"deleting one frees a place", `UPDATE statuses SET deleted_at = now() WHERE name_default = 's1'`, ""},
		{"restoring now fits", `UPDATE statuses SET deleted_at = NULL WHERE name_default = 'gone'`, ""},
		{"another workflow is not limited", newStatus(wq("wf1"), "Extra", "started", "", ""), ""},
		{"moving a status over the limit", `UPDATE statuses SET workflow_id = (SELECT id FROM workflows WHERE name_default = 'Big') WHERE name_default = 'Extra'`, "23514"},
	})
}

// F06-01 (F03-37 trigger check_transition_workflow, active since the statuses exist): both statuses of an edge belong to its workflow.
func TestWorkflowTransitionStatuses(t *testing.T) {
	e := setup(t)
	e.configFixtureRows(t)
	su := e.conn(t, "postgres", "draqen")
	edge := func(wf, from, to string) string {
		return `INSERT INTO workflow_transitions (id, workspace_id, workflow_id, from_status_id, to_status_id, sort_key) VALUES (gen_random_uuid(), '` + wsA.String() + `', ` + wf + `, ` + from + `, ` + to + `, 'b')`
	}
	other := `(SELECT id FROM workflows WHERE name_default = 'Other')`
	runIdTries(t, su, []idTry{
		{"a second workflow", newWorkflow("Other", "", "") + `; ` + newStatus(other, "O1", "started", "", ""), ""},
		{"edge inside the workflow", edge(wq("wf1"), wq("st2"), wq("st3")), ""},
		{"edge from any status", edge(wq("wf1"), "NULL", wq("st3")), ""},
		{"target of another workflow", edge(wq("wf1"), wq("st2"), `(SELECT id FROM statuses WHERE name_default = 'O1')`), "23514"},
		{"source of another workflow", edge(wq("wf1"), `(SELECT id FROM statuses WHERE name_default = 'O1')`, wq("st3")), "23514"},
		{"edge of the other workflow with its own status", edge(other, "NULL", `(SELECT id FROM statuses WHERE name_default = 'O1')`), ""},
		{"moving an edge to the other workflow", `UPDATE workflow_transitions SET workflow_id = ` + other + ` WHERE from_status_id = ` + wq("st2"), "23514"},
		{"target of another workspace", edge(wq("wf1"), wq("st2"), wsB_("st3")), "23514"},
		{"workflow of another workspace", edge(wsB_("wf1"), wq("st2"), wq("st3")), "23514"},
		{"gate of a workflow of another workspace", `INSERT INTO workflow_gates (id, workspace_id, workflow_id, transition_id, gate_type, config) VALUES (gen_random_uuid(), '` + wsA.String() + `', ` + wsB_("wf1") + `, ` + wq("tr1") + `, 'role_in', '{}')`, "23503"},
	})
}
