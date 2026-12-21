//go:build dbtest

package security

import (
	"context"
	_ "embed"
	"strings"
)

//go:embed testdata/planning_prereq.sql
var planningPrereq string

// planningTenant are the 71 tenant tables of the planning base migrations (F10-92, nine modules). Their rows need coherent parents and satisfy checks and triggers a generated INSERT cannot, so the
// owner step creates the planning prerequisite for each suite workspace and each plan inserts one new row; the tables are isolated and attacked by the suite like every other tenant table,
// and tests/roles proves them again table by table.
var planningTenant = strings.Fields(`projects project_teams project_members project_labels project_label_assignments project_subscribers milestones project_updates project_dependencies project_resources
 project_templates project_snapshots initiatives initiative_updates planning_events cycles cycle_snapshots member_capacity cycle_completions cycle_completion_items versions issue_versions releases
 release_pipelines share_links saved_views saved_view_versions saved_view_shares saved_view_subscriptions saved_view_subscription_seen saved_view_pins saved_view_user_state favorites favorite_folders
 recent_items recent_searches dashboards dashboard_widgets dashboard_shares dashboard_schedules dashboard_schedule_runs dashboard_role_templates daily_issue_stats daily_issue_stats_team
 daily_issue_stats_by_label daily_issue_stats_by_customer sla_stats_daily daily_time_stats analytics_watermarks analytics_cache daily_issue_level_counts documents document_versions document_comments
 document_templates document_links doc_updates doc_snapshots doc_rooms collab_connections collab_chunks doc_edit_requests doc_drafts kb_sites kb_translation_groups kb_categories kb_articles kb_article_versions kb_audience_scopes kb_feedback
 kb_search_log kb_deflections kb_article_stats_daily kb_daily_stats kb_slug_redirects kb_event_buffer`)

func init() {
	set := func(ws string) string {
		return "SELECT set_config('app.workspace_id', '" + ws + "', true), set_config('app.is_admin', '1', true);\n"
	}
	prereq := baseWorkspaces + noForce + "SET CONSTRAINTS ALL IMMEDIATE;\n" + identityAtoms +
		set(wsA) + strings.ReplaceAll(identityPrereq, ":WS:", wsA) + strings.ReplaceAll(planningPrereq, ":WS:", wsA) +
		set(wsB) + strings.ReplaceAll(identityPrereq, ":WS:", wsB) + strings.ReplaceAll(planningPrereq, ":WS:", wsB) + force
	for _, n := range planningTenant {
		k := "public." + n
		seedPrereq[k] = prereq
		seedPlans[k] = plan{sql: strings.TrimSpace(planningPlans[n]), owner: true, why: "foreign keys, checks and triggers need coherent parents: the rows come from the planning prerequisite of the owner step (F10-92)"}
		approvals["seedPlan:"+k] = approval{secOwner, review, "", func(_ context.Context, _ env, tabs []table) error { _, err := find(tabs, k); return err }}
	}
	exempt["public.collab_tickets_used"] = "replay guard of the 30 second collab ticket (data-model 04 13.10, F12-U01): the key is a random 128-bit JWT id, no tenant column, no table-level privilege and no DELETE for any runtime role: draqen_app holds the column grant (jti, expires_at) only (B61-COLLAB1) and expired rows are purged by doc.purge_expired_collab_tickets() (B61-COLLAB2)"
	approvals["exempt:public.collab_tickets_used"] = approval{secOwner, review, "expires_at:timestamptz,jti:text", collabTickets("public.collab_tickets_used")}
}
