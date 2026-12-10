//go:build dbtest

package roles

import (
	_ "embed"
	"strings"
	"testing"
)

//go:embed testdata/config_keys.tsv
var configKeys string

func configActualKeys(t testing.TB, e *env) map[string]bool {
	got := map[string]bool{}
	for _, l := range column(t, e, keysSQL, configTables()) {
		got[strings.ReplaceAll(l, "|", "\t")] = true
	}
	return got
}

// configKeyProblems: every key of the expectation exists and no foreign key exists that the data model and the unit do not name.
func configKeyProblems(t testing.TB, e *env) []string {
	got := configActualKeys(t, e)
	want := map[string]bool{}
	var out []string
	for _, f := range parseTSV(configKeys, 6) {
		k := strings.Join(f, "\t")
		want[k] = true
		if !got[k] {
			out = append(out, "missing key: "+strings.Join(f, " | "))
		}
	}
	for l := range got {
		if f := strings.Split(l, "\t"); f[0] == "fk" && !want[l] {
			out = append(out, "foreign key not in the model: "+strings.Join(f, " | "))
		}
	}
	return out
}

// F03-37: primary keys, unique keys and the foreign keys the unit owns (the keys into later modules are not created: workflows, statuses, issue types, templates, issues, files, SLA policies).
func TestConfigKeysMatchTheDataModel(t *testing.T) {
	e := setup(t)
	for _, p := range configKeyProblems(t, e) {
		t.Error(p)
	}
}

// table | unique | columns | partial. Written from the index lists of data-model 03 and the DB fix pass.
var configIndexes = []string{
	"workflow_transitions|f|workflow_id,to_status_id|f", "workflow_transitions|f|workspace_id,from_status_id|t", "workflow_transitions|f|workspace_id,to_status_id|f",
	"workflow_transition_acl|f|transition_id|f", "workflow_transition_acl|f|workspace_id,role_id|t", "workflow_transition_acl|f|workspace_id,group_id|t",
	"workflow_gates|f|transition_id,\"position\"|t", "workflow_gates|f|workflow_id|f", "workflow_gates|f|workspace_id,workflow_id,is_enabled|f",
	"team_issue_types|f|workspace_id,workflow_id|f", "team_issue_types|f|workspace_id,team_id,\"position\"|t", "team_issue_types|f|workspace_id,issue_type_id|f",
	"team_issue_types|f|workspace_id,sla_policy_id|t", "team_issue_types|f|workspace_id,default_template_id|t",
	"status_visibility|f|team_id,status_id|f", "status_visibility|f|workspace_id,status_id|f", "status_visibility|f|workspace_id,role_id|t", "status_visibility|f|workspace_id,group_id|t",
	"status_deletion_plans|t|status_id|t", "status_deletion_plans|f|workspace_id,status_id|f", "status_deletion_plans|f|workspace_id,status,created_at|f",
	"status_deletion_plans|f|workspace_id,workflow_id|f", "status_deletion_plans|f|workspace_id,job_id|t",
	"custom_field_defs|t|workspace_id,seed_key|t", "custom_field_defs|f|workspace_id,sort_key|t", "custom_field_defs|f|workspace_id|t",
	"custom_field_options|f|field_id,sort_key|t",
	"field_configs|f|workspace_id,team_id|t", "field_configs|f|workspace_id,issue_type_id|t", "field_configs|f|workspace_id,level|f", "field_configs|f|workspace_id,custom_field_id|t",
	"field_configs|f|required_status_ids|f",
	"effective_field_configs|f|workspace_id,fields_epoch|f", "effective_field_configs|f|workspace_id,issue_type_id|t",
	"field_change_jobs|t|field_id|t", "field_change_jobs|f|workspace_id,field_id,created_at|f", "field_change_jobs|f|workspace_id,status|f", "field_change_jobs|f|rollback_until|t",
	"field_change_jobs|f|workspace_id,job_id|t", "field_change_backups|f|workspace_id,issue_id|f",
	"config_references|f|workspace_id,target_type,target_id|f", "config_references|f|workspace_id,referrer_type,referrer_id|f",
	"custom_domains|f|workspace_id,status|f", "custom_domains|f|status,last_check_at|t", "custom_domains|f|hostname::text|t",
	"branding|t|scope|t", "branding|f|workspace_id,logo_file_id|t", "branding|f|workspace_id,logo_dark_file_id|t", "branding|f|workspace_id,favicon_file_id|t",
	"blueprint_versions|f|workspace_id,signing_key_id|t",
	"workspace_blueprint_applications|f|workspace_id,applied_at|f", "workspace_blueprint_applications|f|workspace_id,blueprint_id,applied_at|f",
	"workspace_blueprint_applications|f|workspace_id,blueprint_version_id|f", "workspace_blueprint_applications|f|workspace_id,draft_id|t",
}

const indexSQL = `SELECT t.relname || '|' || CASE WHEN i.indisunique THEN 't' ELSE 'f' END || '|' ||
  (SELECT string_agg(regexp_replace(pg_get_indexdef(i.indexrelid, k, true), '^\((.*)\)$', '\1'), ',' ORDER BY k) FROM generate_series(1, i.indnkeyatts) k) || '|' ||
  CASE WHEN i.indpred IS NOT NULL THEN 't' ELSE 'f' END
FROM pg_index i JOIN pg_class t ON t.oid = i.indrelid WHERE t.relnamespace = 'public'::regnamespace AND t.relname = ANY($1) AND NOT i.indisprimary
  AND NOT EXISTS (SELECT 1 FROM pg_constraint c WHERE c.conindid = i.indexrelid AND c.contype IN ('u', 'p', 'x'))`

func configIndexProblems(t testing.TB, e *env) []string {
	got := map[string]bool{}
	for _, l := range column(t, e, indexSQL, configTables()) {
		got[l] = true
	}
	var out []string
	for _, w := range configIndexes {
		if !got[w] {
			out = append(out, "missing index: "+w)
		}
	}
	return out
}

func TestConfigIndexesMatchTheDataModel(t *testing.T) {
	e := setup(t)
	for _, p := range configIndexProblems(t, e) {
		t.Error(p)
	}
}

// Mutations: a removed foreign key, a removed index and a column change are found by the checks above.
func TestConfigKeyAndIndexMutationsAreCaught(t *testing.T) {
	e := setup(t)
	su := e.conn(t, "postgres", "draqen")
	for _, m := range []struct {
		name, brk string
		check     func(testing.TB, *env) []string
	}{
		{"foreign key removed", `ALTER TABLE workflow_gates DROP CONSTRAINT fk_workflow_gates_gate_type`, configKeyProblems},
		{"composite tenant key removed", `ALTER TABLE field_configs DROP CONSTRAINT fk_field_configs_team_id`, configKeyProblems},
		{"index removed", `DROP INDEX ix_workflow_gates_fetch`, configIndexProblems},
		{"column dropped", `ALTER TABLE terminology DROP COLUMN forms`, configColumnProblems},
	} {
		if p := m.check(t, e); len(p) != 0 {
			t.Fatalf("%s: dirty before the mutation: %v", m.name, p)
		}
		if _, err := su.Exec(bg(), m.brk); err != nil {
			t.Fatalf("%s: %v", m.name, err)
		}
		if len(m.check(t, e)) == 0 {
			t.Errorf("mutation %q was not caught", m.name)
		}
		e = setup(t)
		su = e.conn(t, "postgres", "draqen")
	}
}
