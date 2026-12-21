//go:build dbtest

package roles

import (
	_ "embed"
	"strings"
)

//go:embed testdata/planning_columns.tsv
var planningColumns string

//go:embed testdata/planning_tables.txt
var planningTablesTxt string

func planningTables() []string { return strings.Fields(planningTablesTxt) }

// F10-92: the grant matrix rows of the 71 planning tables, four views and the claim-function tables. draqen_app holds table-level privileges as the migrations state (full by default, no DELETE on the versions, snapshots and kb_feedback tables, append-only for the
// event and log tables, read only for the rollups); draqen_rollup is the sole writer of the rollups; draqen_definer holds the column grants of the four claim functions; draqen_public and
// draqen_reporting hold no table privilege (they read the views); no other role holds anything.
var planningApp = func() map[string]string {
	m := map[string]string{}
	for _, t := range planningTables() {
		m[t] = "SELECT,INSERT,UPDATE,DELETE"
	}
	for _, t := range []string{"planning_events", "doc_updates", "kb_search_log"} {
		m[t] = "SELECT,INSERT"
	}
	for _, t := range []string{"dashboard_schedule_runs", "kb_deflections", "cycle_snapshots", "project_snapshots", "saved_view_versions", "document_versions", "doc_snapshots", "kb_article_versions", "kb_feedback"} {
		m[t] = "SELECT,INSERT,UPDATE"
	}
	for _, t := range []string{"daily_issue_stats", "daily_issue_stats_team", "daily_issue_stats_by_label", "daily_issue_stats_by_customer", "sla_stats_daily", "daily_time_stats", "daily_issue_level_counts", "analytics_watermarks", "kb_article_stats_daily", "kb_daily_stats"} {
		m[t] = "SELECT"
	}
	return m
}()

var planningRollup = map[string]bool{"daily_issue_stats": true, "daily_issue_stats_team": true, "daily_issue_stats_by_label": true, "daily_issue_stats_by_customer": true, "sla_stats_daily": true,
	"daily_time_stats": true, "daily_issue_level_counts": true, "analytics_watermarks": true, "analytics_cache": true, "kb_article_stats_daily": true, "kb_daily_stats": true}

// planningDefiner: select columns, update columns of draqen_definer per table (the claim functions).
var planningDefiner = map[string][2]string{
	"dashboard_schedules":      {"id,workspace_id,next_run_at,is_enabled,deleted_at", "next_run_at"},
	"saved_view_subscriptions": {"id,workspace_id,next_check_at,is_paused", "next_check_at"},
	"doc_rooms":                {"document_id,workspace_id,state,connection_count,last_activity_at,lease_until", "lease_owner,lease_until"},
	"kb_articles":              {"id,workspace_id,status,scheduled_publish_at,deleted_at", ""},
}

func in(list, c string) bool { return list != "" && strings.Contains(","+list+",", ","+c+",") }

func init() {
	cols := map[string][]string{}
	for _, f := range parseTSV(planningColumns, 6) {
		cols[f[0]] = append(cols[f[0]], f[1])
	}
	for _, t := range planningTables() {
		app := planningApp[t]
		for _, priv := range []string{"SELECT", "INSERT", "UPDATE"} {
			for _, c := range cols[t] {
				matrix = append(matrix, want{"draqen_app", t, priv, c, in(app, priv)})
			}
		}
		matrix = append(matrix, want{role: "draqen_app", rel: t, priv: "DELETE", allowed: in(app, "DELETE")})
		for _, priv := range []string{"SELECT", "INSERT", "UPDATE"} {
			for _, c := range cols[t] {
				matrix = append(matrix, want{"draqen_rollup", t, priv, c, planningRollup[t]})
			}
		}
		matrix = append(matrix, want{role: "draqen_rollup", rel: t, priv: "DELETE", allowed: planningRollup[t]})
		for _, priv := range []string{"SELECT", "INSERT", "UPDATE"} {
			for _, c := range cols[t] {
				matrix = append(matrix, want{"draqen_instance", t, priv, c, false})
			}
		}
		matrix = append(matrix, want{role: "draqen_instance", rel: t, priv: "DELETE", allowed: false})
		d := planningDefiner[t]
		for i, priv := range []string{"SELECT", "UPDATE"} {
			for _, c := range cols[t] {
				matrix = append(matrix, want{"draqen_definer", t, priv, c, in(d[i], c)})
			}
		}
		for _, r := range []string{"draqen_worker", "draqen_system", "draqen_authn", "draqen_public", "draqen_reporting"} {
			for _, priv := range []string{"SELECT", "INSERT", "UPDATE", "DELETE"} {
				matrix = append(matrix, want{role: r, rel: t, priv: priv})
			}
		}
		matrix = append(matrix, want{role: "draqen_definer", rel: t, priv: "INSERT"}, want{role: "draqen_definer", rel: t, priv: "DELETE"})
	}
	// the views: analytics_health for draqen_app, the two public views for draqen_public; nobody else
	views := map[string]string{"analytics_health": "draqen_app", "kb_public_categories": "draqen_public", "kb_public_articles": "draqen_public"}
	for v, reader := range views {
		for _, r := range []string{"draqen_app", "draqen_worker", "draqen_system", "draqen_authn", "draqen_public", "draqen_reporting", "draqen_rollup", "draqen_instance"} {
			matrix = append(matrix, want{role: r, rel: v, priv: "SELECT", allowed: r == reader})
			matrix = append(matrix, want{role: r, rel: v, priv: "INSERT"})
		}
	}
}
