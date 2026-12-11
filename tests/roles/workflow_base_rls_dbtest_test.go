//go:build dbtest

package roles

import (
	"context"
	"strings"
	"testing"
)

var workflowTables = []string{"workflows", "statuses", "team_role_defaults", "project_role_defaults"}

// F06-01: RLS is enabled and forced with the canonical policy of config_epochs on the four tables; draqen_app sees and writes only its workspace.
func TestWorkflowRLS(t *testing.T) {
	e := setup(t)
	e.configFixtureRows(t)
	ref := column(t, e, `SELECT coalesce(pg_get_expr(polqual, polrelid), '') || ' / ' || coalesce(pg_get_expr(polwithcheck, polrelid), '') FROM pg_policy WHERE polrelid = 'config_epochs'::regclass AND polname = 'ws_isolation'`)
	for _, tbl := range workflowTables {
		if got := column(t, e, `SELECT relrowsecurity::text || relforcerowsecurity::text FROM pg_class WHERE oid = $1::regclass`, tbl); got[0] != "truetrue" {
			t.Errorf("%s: RLS enabled+forced = %s", tbl, got[0])
		}
		got := column(t, e, `SELECT coalesce(pg_get_expr(polqual, polrelid), '') || ' / ' || coalesce(pg_get_expr(polwithcheck, polrelid), '') FROM pg_policy WHERE polrelid = $1::regclass AND polname = 'ws_isolation' AND polcmd = '*'`, tbl)
		if len(ref) != 1 || len(got) != 1 || got[0] != ref[0] {
			t.Errorf("%s: tenant policy %v, want %v", tbl, got, ref)
		}
		if n := column(t, e, `SELECT count(*)::text FROM pg_policy WHERE polrelid = $1::regclass`, tbl); n[0] != "1" {
			t.Errorf("%s: %s policies, want 1", tbl, n[0])
		}
	}
	tx, done := issTx(e, t, wsA, iq(wsA, "u1"), "internal")
	defer done()
	for _, tbl := range []string{"workflows", "statuses"} {
		if got := val(t, tx, `SELECT (count(*) FILTER (WHERE workspace_id = $1) > 0)::text || (count(*) FILTER (WHERE workspace_id <> $1))::text FROM `+tbl, wsA); got != "true0" {
			t.Errorf("%s: own rows and foreign rows seen: %s", tbl, got)
		}
	}
	must(t, tx, `SAVEPOINT s`)
	_, err := tx.Exec(context.Background(), `INSERT INTO workflows (id, workspace_id, name_i18n, name_default) VALUES (gen_random_uuid(), $1, '{}', 'Foreign')`, wsB)
	if sqlState(err) != "42501" {
		t.Errorf("a workflow of another workspace: state %q (%v), want 42501", sqlState(err), err)
	}
}

// F06-01: the grants are draqen_app only; nobody can DELETE a status or a workflow (soft delete and archive only); no role but draqen_app reads or writes the tables.
func TestWorkflowGrants(t *testing.T) {
	e := setup(t)
	for _, r := range column(t, e, `SELECT rolname FROM pg_roles WHERE rolname LIKE 'draqen\_%' AND rolname <> 'draqen_migrate' ORDER BY 1`) {
		for _, tbl := range workflowTables {
			for _, p := range []string{"SELECT", "INSERT", "UPDATE", "DELETE", "TRUNCATE", "REFERENCES", "TRIGGER"} {
				got := column(t, e, `SELECT has_table_privilege($1, $2, $3)::text`, r, tbl, p)[0] == "true"
				want := r == "draqen_app" && (p == "SELECT" || p == "INSERT" || (p == "DELETE" && strings.HasSuffix(tbl, "_defaults")))
				if p == "UPDATE" {
					got = column(t, e, `SELECT (has_any_column_privilege($1, $2, 'UPDATE') AND NOT has_table_privilege($1, $2, 'UPDATE'))::text`, r, tbl)[0] == "true"
					want = r == "draqen_app"
				}
				if got != want {
					t.Errorf("%s %s on %s: %v, want %v", r, p, tbl, got, want)
				}
			}
		}
	}
	if got := column(t, e, `SELECT has_table_privilege('public', 'statuses', 'DELETE')::text`)[0]; got != "false" {
		t.Errorf("PUBLIC can delete statuses")
	}
	if got := column(t, e, `SELECT has_column_privilege('draqen_app', 'statuses', 'workflow_id', 'UPDATE')::text`)[0]; got != "false" {
		t.Errorf("the workflow of a status can be changed")
	}
}

// F06-01: every foreign key of the module and the ones it adds to earlier modules is validated, and the keys that cross a workspace are refused.
func TestWorkflowForeignKeysValidated(t *testing.T) {
	e := setup(t)
	want := []string{"fk_teams_default_workflow_id", "fk_workflow_transitions_workflow_id", "fk_workflow_transitions_from_status_id", "fk_workflow_transitions_to_status_id", "fk_workflow_gates_workflow_id",
		"fk_team_issue_types_workflow_id", "fk_status_visibility_status_id", "fk_status_deletion_plans_workflow_id", "fk_status_deletion_plans_status_id", "fk_issues_status_id"}
	got := column(t, e, `SELECT conname FROM pg_constraint WHERE contype = 'f' AND convalidated AND conname = ANY ($1) ORDER BY 1`, want)
	if len(got) != len(want) {
		t.Errorf("validated foreign keys: %v, want %d of %v", got, len(want), want)
	}
	if bad := column(t, e, `SELECT conrelid::regclass::text || '.' || conname FROM pg_constraint WHERE contype = 'f' AND NOT convalidated AND connamespace = 'public'::regnamespace`); len(bad) != 0 {
		t.Errorf("not validated foreign keys: %v", bad)
	}
}

// F06-01: the keys of earlier modules into workflows and statuses are composite and tenant bound.
func TestWorkflowCrossModuleKeys(t *testing.T) {
	e := setup(t)
	e.configFixtureRows(t)
	su := e.conn(t, "postgres", "draqen")
	w := "'" + wsA.String() + "'"
	runIdTries(t, su, []idTry{
		{"team default workflow of the workspace", `UPDATE teams SET default_workflow_id = ` + wq("wf1") + ` WHERE id = ` + wq("t1"), ""},
		{"team default workflow of another workspace", `UPDATE teams SET default_workflow_id = ` + wsB_("wf1") + ` WHERE id = ` + wq("t1"), "23503"},
		{"issue in a status of another workspace", `UPDATE issues SET status_id = ` + wsB_("st1") + ` WHERE id = ` + wq("is1"), "23514"},
		{"team issue type bound to a missing workflow", `INSERT INTO team_issue_types (workspace_id, team_id, issue_type_id, workflow_id) VALUES (` + w + `, ` + wq("t2") + `, ` + wq("it1") + `, gen_random_uuid())`, "23503"},
		{"visibility of a missing status", `INSERT INTO status_visibility (id, workspace_id, team_id, status_id, subject_type) VALUES (gen_random_uuid(), ` + w + `, ` + wq("t1") + `, gen_random_uuid(), 'everyone')`, "23503"},
		{"deletion plan of a status of another workspace", `UPDATE status_deletion_plans SET status_id = ` + wsB_("st1"), "23503"},
		{"a status that issues use cannot be deleted", `DELETE FROM statuses WHERE id = ` + wq("st1"), "23503"},
		{"a workflow with statuses cannot be deleted", `DELETE FROM workflows WHERE id = ` + wq("wf1"), "23503"},
	})
}
