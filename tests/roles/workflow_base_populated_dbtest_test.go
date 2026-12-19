//go:build dbtest

package roles

import "testing"

// F06-01: the module rolls forward over a populated database: rows exist in teams, issue types and config tables before the workflow files run; the keys added NOT VALID
// validate, no row is touched, and the new tables work afterwards.
func TestWorkflowRollsForwardOnPopulatedDatabase(t *testing.T) {
	e := setupFS(t, copyWithout(t, "2026121008", "20261212090000_", "20261213120000_fk_")) // the cycles, sla and email keys on statuses need the workflow tables
	su := e.conn(t, "postgres", "draqen")
	w, u := wsA.String(), "md5('"+wsA.String()+"u1')::uuid"
	for _, s := range []string{
		`INSERT INTO users (id, kind, email, name, claimed_at) VALUES (` + u + `, 'human', 'owner@example.test', 'Owner', now())`,
		`INSERT INTO workspaces (id, slug, name, mode, security_policy, created_by_id) VALUES ('` + w + `', 'w1', 'W', 'cross_company', '{"v": 1}', ` + u + `)`,
		`INSERT INTO teams (id, workspace_id, key, name, sort_key) VALUES (` + wq("t1") + `, '` + w + `', 'ENG', 'Eng', 'a')`,
		`INSERT INTO issue_types (id, workspace_id, key, name, plural_name) VALUES (` + wq("it1") + `, '` + w + `', 'bug', '{"en": "Bug"}', '{"en": "Bugs"}')`,
		`INSERT INTO custom_field_defs (id, workspace_id, key, type, name_i18n, sort_key) VALUES (` + wq("cf1") + `, '` + w + `', 'severity', 'select', '{"en": "S"}', 'a')`,
	} {
		suExec(t, su, s)
	}
	e.mig = nil
	if n := e.migrateUp(t); n != 8 {
		t.Errorf("%d migrations applied, want the 5 of module workflow (archive guard of F06-06 included) and the cycles, sla and email keys on statuses", n)
	}
	if got := column(t, e, `SELECT count(*)::text FROM teams WHERE workspace_id = $1`, wsA); got[0] != "1" {
		t.Errorf("teams after the roll forward: %s", got[0])
	}
	if bad := column(t, e, `SELECT conname FROM pg_constraint WHERE contype = 'f' AND NOT convalidated`); len(bad) != 0 {
		t.Errorf("not validated keys: %v", bad)
	}
	suExec(t, su, `INSERT INTO workflows (id, workspace_id, name_i18n, name_default) VALUES (`+wq("wf1")+`, '`+w+`', '{}', 'Software')`)
	suExec(t, su, `UPDATE teams SET default_workflow_id = `+wq("wf1")+` WHERE id = `+wq("t1"))
}
