//go:build dbtest

package roles

import (
	_ "embed"
	"strings"
	"testing"
)

//go:embed testdata/f1444_columns.tsv
var f14Columns string

//go:embed testdata/f1444_tables.txt
var f14TablesTxt string

func f14Tables() []string { return strings.Fields(f14TablesTxt) }

// f14Modules is the module of each table of F14-44 (design note 5.1: by tables, not by feature id).
var f14Modules = map[string]string{
	"customers": "customer_tiers customers customer_health_configs customer_domains customer_contacts customer_notes customer_requests customer_request_issues customer_merges customer_merge_items",
	"sla":       "calendars calendar_hours holidays sla_calendar_assignments sla_policies sla_policy_versions sla_targets sla_applicability_rules sla_pause_rules sla_escalation_steps issue_sla issue_sla_pauses sla_overrides",
	"desk":      "canned_response_categories canned_responses canned_response_translations macros template_usage_daily csat_survey_templates csat_surveys csat_responses presence",
	"email":     "email_domains intake_sources email_addresses email_messages email_message_attachments issue_email_participants email_suppressions email_loop_state",
}

// F14-44: the catalog matches f1444_columns.tsv (type, nullability, default, generated) for all 40 tables, every table has ENABLE and FORCE ROW LEVEL SECURITY and the one canonical
// policy ws_isolation, UNIQUE (workspace_id, id), none is partitioned (the data model partitions nothing in domain 05), and the two ephemeral tables are UNLOGGED.
func TestF14BaseSchema(t *testing.T) {
	e := setup(t)
	total := 0
	for _, l := range f14Modules {
		total += len(strings.Fields(l))
	}
	if n := len(f14Tables()); n != 40 || total != 40 {
		t.Fatalf("the table list has %d tables and the modules %d, want 40", n, total)
	}
	want := map[string]bool{}
	for _, f := range parseTSV(f14Columns, 6) {
		want[strings.Join(f[:6], "|")] = true
	}
	got := column(t, e, `SELECT c.relname || '|' || a.attname || '|' || format_type(a.atttypid, a.atttypmod) || '|' || CASE WHEN a.attnotnull THEN 'not null' ELSE 'null' END || '|' || btrim(regexp_replace(coalesce(pg_get_expr(d.adbin, d.adrelid), ''), '\s+', ' ', 'g')) || '|' || CASE WHEN a.attgenerated <> '' THEN 'generated' ELSE '' END
	  FROM pg_class c JOIN pg_attribute a ON a.attrelid = c.oid AND a.attnum > 0 AND NOT a.attisdropped LEFT JOIN pg_attrdef d ON d.adrelid = c.oid AND d.adnum = a.attnum
	  WHERE c.relnamespace = 'public'::regnamespace AND c.relkind IN ('r', 'p') AND c.relname = ANY($1)`, f14Tables())
	if len(got) != len(want) {
		t.Errorf("catalog has %d columns, the file %d", len(got), len(want))
	}
	for _, g := range got {
		if !want[g] {
			t.Errorf("column not in f1444_columns.tsv: %s", g)
		}
	}
	for _, r := range column(t, e, `SELECT c.relname FROM pg_class c WHERE c.relnamespace = 'public'::regnamespace AND c.relkind = 'r' AND c.relname = ANY($1)
	  AND NOT (c.relrowsecurity AND c.relforcerowsecurity)`, f14Tables()) {
		t.Errorf("%s: row level security is not enabled and forced", r)
	}
	for _, r := range column(t, e, `SELECT c.relname FROM pg_class c WHERE c.relnamespace = 'public'::regnamespace AND c.relkind = 'r' AND c.relname = ANY($1)
	  AND (SELECT count(*) FROM pg_policy p WHERE p.polrelid = c.oid AND p.polname = 'ws_isolation' AND p.polpermissive AND p.polcmd = '*' AND p.polroles = '{0}') <> 1`, f14Tables()) {
		t.Errorf("%s: the policy ws_isolation is missing or not the permissive all-command policy for everyone", r)
	}
	if n := column(t, e, `SELECT count(*)::text FROM pg_class WHERE relname = ANY($1) AND relkind = 'r'`, f14Tables()); n[0] != "40" {
		t.Errorf("%s of 40 tables exist as plain tables (none may be partitioned)", n[0])
	}
	for _, r := range column(t, e, `SELECT c.relname FROM pg_class c WHERE c.relnamespace = 'public'::regnamespace AND c.relkind = 'r' AND c.relname = ANY($1)
	  AND NOT EXISTS (SELECT 1 FROM pg_constraint k WHERE k.conrelid = c.oid AND k.contype IN ('u', 'p') AND (SELECT array_agg(a.attname::text ORDER BY array_position(k.conkey, a.attnum)) FROM pg_attribute a WHERE a.attrelid = c.oid AND a.attnum = ANY (k.conkey))::text[] = ARRAY['workspace_id', 'id'])`, f14Tables()) {
		t.Errorf("%s: no unique key on exactly (workspace_id, id)", r)
	}
	for _, tb := range []string{"presence", "email_loop_state"} {
		if n := column(t, e, `SELECT 'x' FROM pg_class WHERE relname = $1 AND relpersistence = 'u'`, tb); len(n) != 1 {
			t.Errorf("%s is not UNLOGGED", tb)
		}
	}
	if n := column(t, e, `SELECT 'x' FROM pg_class WHERE relname = ANY($1) AND relpersistence = 'u'`, f14Tables()); len(n) != 2 {
		t.Errorf("%d unlogged tables, want 2", len(n))
	}
}
