//go:build dbtest

package security

import (
	"context"
	_ "embed"
	"strings"
)

//go:embed testdata/f14_prereq.sql
var f14Prereq string

// f14Tenant are the 42 tenant tables (the 40 of F14-44, customer_projects of F14-U-01 and customer_events of F14-U-05) of the service desk base migrations (F14-44: customers, sla, desk, email). Their rows need coherent parents and satisfy checks and triggers a generated
// INSERT cannot, so the owner step creates the F14 prerequisite for each suite workspace and each plan inserts one new row; the tables are isolated and attacked by the suite like every other
// tenant table, and tests/roles proves them again table by table.
var f14Tenant = strings.Fields(`customer_tiers customers customer_health_configs customer_domains customer_contacts customer_notes customer_requests customer_request_issues customer_merges customer_merge_items customer_projects customer_events
 calendars calendar_hours holidays sla_calendar_assignments sla_policies sla_policy_versions sla_targets sla_applicability_rules sla_pause_rules sla_escalation_steps issue_sla issue_sla_pauses sla_overrides
 canned_response_categories canned_responses canned_response_translations macros template_usage_daily csat_survey_templates csat_surveys csat_responses presence
 email_domains intake_sources email_addresses email_messages email_message_attachments issue_email_participants email_suppressions email_loop_state`)

func init() {
	set := func(ws string) string {
		return "SELECT set_config('app.workspace_id', '" + ws + "', true), set_config('app.is_admin', '1', true);\n"
	}
	prereq := baseWorkspaces + noForce + "SET CONSTRAINTS ALL IMMEDIATE;\n" + identityAtoms +
		set(wsA) + strings.ReplaceAll(identityPrereq, ":WS:", wsA) + strings.ReplaceAll(f14Prereq, ":WS:", wsA) +
		set(wsB) + strings.ReplaceAll(identityPrereq, ":WS:", wsB) + strings.ReplaceAll(f14Prereq, ":WS:", wsB) + force
	for _, n := range f14Tenant {
		k := "public." + n
		seedPrereq[k] = prereq
		seedPlans[k] = plan{sql: strings.TrimSpace(f14Plans[n]), owner: true, oneRow: n == "customer_health_configs", why: "foreign keys, checks and triggers need coherent parents: the rows come from the F14 prerequisite of the owner step (F14-44)"}
		approvals["seedPlan:"+k] = approval{secOwner, review, "", func(_ context.Context, _ env, tabs []table) error { _, err := find(tabs, k); return err }}
	}
}
