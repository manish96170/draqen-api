//go:build dbtest

package security

import (
	"context"
	"strings"
)

// workflowTenant are the four tenant tables of the workflow base migrations (F06-01). Their rows need coherent parents (a role field, a team, a workflow) and satisfy checks and triggers a
// generated INSERT cannot, so the owner step reuses the config prerequisite (workflow wf1, its statuses, the role field cf2) and each plan inserts one new row; the tables are isolated and
// attacked by the suite like every other tenant table, and tests/roles proves them again table by table.
var workflowTenant = []string{"workflows", "statuses", "team_role_defaults", "project_role_defaults"}

var workflowPlans = map[string]string{
	"workflows": `INSERT INTO public.workflows (id, workspace_id, name_i18n, name_default) VALUES (gen_random_uuid(), ` + w0 + `, '{}', ` + rnd + `)`,
	"statuses": cte("w", "workflows", "name_i18n, name_default", `'{}', `+rnd) + `INSERT INTO public.statuses (id, workspace_id, workflow_id, name_i18n, name_default, category, sort_key) ` +
		`SELECT gen_random_uuid(), ` + w0 + `, id, '{}', ` + rnd + `, 'started', 'z' FROM w`,
	"team_role_defaults": cte("t", "teams", "key, name, sort_key", newKey+`, 'p', 'a'`) + `INSERT INTO public.team_role_defaults (id, workspace_id, team_id, field_id, user_id, sort_key) ` +
		`SELECT gen_random_uuid(), ` + w0 + `, id, ` + pid("cf2") + `, ` + pid("u3") + `, 'z' FROM t`,
	"project_role_defaults": `INSERT INTO public.project_role_defaults (id, workspace_id, project_id, field_id, user_id, sort_key) VALUES (gen_random_uuid(), ` + w0 + `, gen_random_uuid(), ` + pid("cf2") + `, ` + pid("u3") + `, 'z')`,
}

func init() {
	set := func(ws string) string {
		return "SELECT set_config('app.workspace_id', '" + ws + "', true), set_config('app.is_admin', '1', true);\n"
	}
	prereq := baseWorkspaces + noForce + "SET CONSTRAINTS ALL IMMEDIATE;\n" + identityAtoms +
		set(wsA) + strings.ReplaceAll(identityPrereq, ":WS:", wsA) + strings.ReplaceAll(configPrereq, ":WS:", wsA) +
		set(wsB) + strings.ReplaceAll(identityPrereq, ":WS:", wsB) + strings.ReplaceAll(configPrereq, ":WS:", wsB) + force
	for _, n := range workflowTenant {
		k := "public." + n
		seedPrereq[k] = prereq
		seedPlans[k] = plan{sql: strings.TrimSpace(workflowPlans[n]), owner: true, why: "foreign keys, checks and triggers need coherent parents: the rows come from the config prerequisite of the owner step (F06-01)"}
		approvals["seedPlan:"+k] = approval{secOwner, review, "", func(_ context.Context, _ env, tabs []table) error { _, err := find(tabs, k); return err }}
	}
}
