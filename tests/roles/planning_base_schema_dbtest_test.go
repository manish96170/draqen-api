//go:build dbtest

package roles

import (
	"context"
	"strings"
	"testing"

	"github.com/google/uuid"
)

// planningModules is the module of each table of F10-92 (design note 5.1: by tables, not by feature id).
var planningModules = map[string]string{
	"planning":   "projects project_teams project_members project_labels project_label_assignments project_subscribers milestones project_updates project_dependencies project_resources project_templates project_snapshots initiatives initiative_updates planning_events",
	"cycles":     "cycles cycle_snapshots member_capacity cycle_completions cycle_completion_items",
	"releases":   "versions issue_versions releases release_pipelines",
	"views":      "share_links saved_views saved_view_versions saved_view_shares saved_view_subscriptions saved_view_subscription_seen saved_view_pins saved_view_user_state favorites favorite_folders recent_items recent_searches",
	"dashboards": "dashboards dashboard_widgets dashboard_shares dashboard_schedules dashboard_schedule_runs dashboard_role_templates",
	"analytics":  "daily_issue_stats daily_issue_stats_team daily_issue_stats_by_label daily_issue_stats_by_customer sla_stats_daily daily_time_stats analytics_watermarks analytics_cache daily_issue_level_counts",
	"docs":       "documents document_versions document_comments document_templates document_links",
	"collab":     "doc_updates doc_snapshots doc_rooms collab_connections",
	"kb":         "kb_sites kb_translation_groups kb_categories kb_articles kb_article_versions kb_audience_scopes kb_feedback kb_search_log kb_deflections kb_article_stats_daily kb_daily_stats",
}

var planningPartitioned = []string{"planning_events", "dashboard_schedule_runs", "daily_issue_stats", "sla_stats_daily", "daily_time_stats", "daily_issue_level_counts", "doc_updates", "kb_search_log"}

// F10-92: the catalog matches planning_columns.tsv (type, nullability, default, generated) for all 71 tables, every table has ENABLE and FORCE ROW LEVEL SECURITY and the one canonical
// policy ws_isolation, UNIQUE (workspace_id, id[, partition key]), and the partitioned tables are registered and gated.
func TestPlanningBaseSchema(t *testing.T) {
	e := setup(t)
	if n := len(planningTables()); n != 71 {
		t.Fatalf("the table list has %d tables, want 71", n)
	}
	total := 0
	for _, l := range planningModules {
		total += len(strings.Fields(l))
	}
	if total != 71 {
		t.Fatalf("modules list %d tables", total)
	}
	want := map[string]bool{}
	for _, f := range parseTSV(planningColumns, 6) {
		want[strings.Join(f[:6], "|")] = true
	}
	got := column(t, e, `SELECT c.relname || '|' || a.attname || '|' || format_type(a.atttypid, a.atttypmod) || '|' || CASE WHEN a.attnotnull THEN 'not null' ELSE 'null' END || '|' || btrim(regexp_replace(coalesce(pg_get_expr(d.adbin, d.adrelid), ''), '\s+', ' ', 'g')) || '|' || CASE WHEN a.attgenerated <> '' THEN 'generated' ELSE '' END
	  FROM pg_class c JOIN pg_attribute a ON a.attrelid = c.oid AND a.attnum > 0 AND NOT a.attisdropped LEFT JOIN pg_attrdef d ON d.adrelid = c.oid AND d.adnum = a.attnum
	  WHERE c.relnamespace = 'public'::regnamespace AND c.relkind IN ('r', 'p') AND c.relname = ANY($1)`, planningTables())
	if len(got) != len(want) {
		t.Errorf("catalog has %d columns, the file %d", len(got), len(want))
	}
	for _, g := range got {
		if !want[g] {
			t.Errorf("column not in planning_columns.tsv: %s", g)
		}
	}
	for _, r := range column(t, e, `SELECT c.relname FROM pg_class c WHERE c.relnamespace = 'public'::regnamespace AND c.relkind IN ('r', 'p') AND c.relname = ANY($1)
	  AND NOT (c.relrowsecurity AND c.relforcerowsecurity)`, planningTables()) {
		t.Errorf("%s: row level security is not enabled and forced", r)
	}
	for _, r := range column(t, e, `SELECT c.relname FROM pg_class c WHERE c.relnamespace = 'public'::regnamespace AND c.relkind IN ('r', 'p') AND c.relname = ANY($1)
	  AND (SELECT count(*) FROM pg_policy p WHERE p.polrelid = c.oid AND p.polname = 'ws_isolation' AND p.polpermissive AND p.polcmd = '*' AND p.polroles = '{0}') <> 1`, planningTables()) {
		t.Errorf("%s: the policy ws_isolation is missing or not the permissive all-command policy for everyone", r)
	}
	for m, l := range planningModules {
		for _, tb := range strings.Fields(l) {
			if n := column(t, e, `SELECT 'x' FROM pg_class WHERE relname = $1 AND relnamespace = 'public'::regnamespace`, tb); len(n) != 1 {
				t.Errorf("%s (%s) is missing", tb, m)
			}
		}
	}
	for _, r := range column(t, e, `SELECT c.relname FROM pg_class c WHERE c.relnamespace = 'public'::regnamespace AND c.relkind IN ('r', 'p') AND c.relname = ANY($1)
	  AND NOT EXISTS (SELECT 1 FROM pg_constraint k WHERE k.conrelid = c.oid AND k.contype IN ('u', 'p') AND (SELECT array_agg(a.attname::text ORDER BY array_position(k.conkey, a.attnum)) FROM pg_attribute a WHERE a.attrelid = c.oid AND a.attnum = ANY (k.conkey))::text[] @> ARRAY['workspace_id', 'id'])`, planningTables()) {
		t.Errorf("%s: no unique key on (workspace_id, id)", r)
	}
	planningPartitionChecks(t, e)
	for _, tb := range []string{"analytics_cache", "collab_connections"} {
		if n := column(t, e, `SELECT 'x' FROM pg_class WHERE relname = $1 AND relpersistence = 'u'`, tb); len(n) != 1 {
			t.Errorf("%s is not UNLOGGED", tb)
		}
	}
}

// the deferred foreign keys of the other modules exist, each validated: issues to projects, milestones and cycles, security_default_rules to projects, cycles to documents.
func TestPlanningBaseDeferredForeignKeys(t *testing.T) {
	e := setup(t)
	for _, k := range []string{"issues.fk_issues_project_id", "issues.fk_issues_milestone_id", "issues.fk_issues_cycle_id", "security_default_rules.fk_security_default_rules_project_id", "cycles.fk_cycles_review_document_id"} {
		p := strings.SplitN(k, ".", 2)
		if n := column(t, e, `SELECT 'x' FROM pg_constraint WHERE conrelid = $1::regclass AND conname = $2 AND convalidated AND contype = 'f'`, p[0], p[1]); len(n) != 1 {
			t.Errorf("%s is missing or not validated", k)
		}
	}
	for _, c := range []string{"projects.fk_projects_latest_update_id", "kb_articles.fk_kb_articles_published_version_id", "kb_articles.fk_kb_articles_draft_version_id"} {
		p := strings.SplitN(c, ".", 2)
		if n := column(t, e, `SELECT 'x' FROM pg_constraint WHERE conrelid = $1::regclass AND conname = $2 AND convalidated AND condeferrable AND condeferred`, p[0], p[1]); len(n) != 1 {
			t.Errorf("%s is missing, not validated or not deferred", c)
		}
	}
	_ = context.Background
	_ = uuid.Nil
}

func planningPartitionChecks(t *testing.T, e *env) {
	t.Helper()
	for _, p := range planningPartitioned {
		if n := column(t, e, `SELECT 'x' FROM partition_registry WHERE parent_table = $1 AND partition_name = $1 || '_default'`, p); len(n) != 1 {
			t.Errorf("%s: DEFAULT partition is not registered", p)
		}
		if n := column(t, e, `SELECT 'x' FROM partition_gate WHERE parent_table = $1`, p); len(n) != 1 {
			t.Errorf("%s: no partition_gate row", p)
		}
		if n := column(t, e, `SELECT 'x' FROM pg_trigger WHERE tgrelid = ($1 || '_default')::regclass AND tgname IN ('partition_default_count', 'partition_default_truncate')`, p); len(n) != 2 {
			t.Errorf("%s: the default partition guards are missing", p)
		}
		if n := column(t, e, `SELECT 'x' FROM pg_class WHERE relname = $1 AND relkind = 'p'`, p); len(n) != 1 {
			t.Errorf("%s is not partitioned", p)
		}
	}
}
