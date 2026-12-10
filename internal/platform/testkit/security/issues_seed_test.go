//go:build dbtest

package security

import (
	"context"
	_ "embed"
	"strings"
)

//go:embed testdata/issues_prereq.sql
var issuesPrereq string

// issuesTenant are the 33 tenant tables of the issues base migrations (F04-U50). Their rows need coherent parents (teams, members, issues, a level) and satisfy checks and triggers a generated
// INSERT cannot, so the owner step creates the issues prerequisite for each suite workspace and each plan inserts one new row; the tables are isolated and attacked by the suite like every other
// tenant table, and tests/roles proves them again table by table.
var issuesTenant = strings.Fields(`issue_types issue_type_rules resolutions team_counters team_issue_counts labels components security_levels security_level_owners security_level_members security_default_rules
 issues issue_support issue_stats issue_assignees issue_labels issue_components issue_relations issue_subscribers checklist_items files comments attachments reactions mentions worklogs issue_events
 issue_text_versions issue_undo_entries issue_drafts issue_templates issue_merges external_refs`)

func init() {
	set := func(ws string) string {
		return "SELECT set_config('app.workspace_id', '" + ws + "', true), set_config('app.is_admin', '1', true);\n"
	}
	prereq := baseWorkspaces + noForce + "SET CONSTRAINTS ALL IMMEDIATE;\n" + identityAtoms +
		set(wsA) + strings.ReplaceAll(identityPrereq, ":WS:", wsA) + strings.ReplaceAll(issuesPrereq, ":WS:", wsA) +
		set(wsB) + strings.ReplaceAll(identityPrereq, ":WS:", wsB) + strings.ReplaceAll(issuesPrereq, ":WS:", wsB) + force
	for _, n := range issuesTenant {
		k := "public." + n
		seedPrereq[k] = prereq
		seedPlans[k] = plan{sql: strings.TrimSpace(issuesPlans[n]), owner: true, why: "foreign keys, checks and triggers need coherent parents: the rows come from the issues prerequisite of the owner step (F04-U50)"}
		approvals["seedPlan:"+k] = approval{secOwner, review, "", func(_ context.Context, _ env, tabs []table) error { _, err := find(tabs, k); return err }}
	}
}
