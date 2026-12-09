//go:build dbtest

package roles

import (
	"context"
	"sort"
	"strings"
	"testing"
)

var u108Tenant = []string{"integrations", "user_integration_accounts", "integration_event_receipts", "rules", "rule_scope_items", "rule_references",
	"rule_schedules", "rule_delays", "rule_chain_visits", "rule_stats_daily", "rule_runs", "rule_run_actions"}

// F00-U108: exact columns, RLS shape, partition registration and seeds of the 14 tables.
func TestU108TablesShape(t *testing.T) {
	e := setup(t)
	for rel, want := range u108Columns {
		got := column(t, e, `SELECT column_name FROM information_schema.columns WHERE table_schema = 'public' AND table_name = $1`, rel)
		sort.Strings(got)
		if strings.Join(got, ",") != want {
			t.Errorf("%s columns = %v, want %s", rel, got, want)
		}
	}
	for _, rel := range u108Tenant {
		if got := scalarOf(e, t, `SELECT relrowsecurity::text || relforcerowsecurity::text FROM pg_class WHERE oid = $1::regclass`, rel); got != "truetrue" {
			t.Errorf("%s row level security: %s", rel, got)
		}
		if got := scalarOf(e, t, `SELECT count(*)::text FROM pg_policies WHERE tablename = $1 AND policyname = 'ws_isolation' AND qual = $2 AND with_check = $2`, rel, canon); got != "1" {
			t.Errorf("%s has no canonical ws_isolation policy", rel)
		}
	}
	for _, rel := range []string{"rule_templates", "gate_types"} {
		if got := scalarOf(e, t, `SELECT count(*)::text FROM information_schema.columns WHERE table_name = $1 AND column_name = 'workspace_id'`, rel); got != "0" {
			t.Errorf("%s is an instance registry but has a workspace_id", rel)
		}
	}
	for _, p := range []string{"integration_event_receipts", "rule_runs", "rule_run_actions"} {
		if got := scalarOf(e, t, `SELECT count(*)::text FROM partition_registry WHERE parent_table = $1 AND class = 'M' AND state = 'attached'`, p); got != "4" {
			t.Errorf("%s: %s registered partitions, want 4 (DEFAULT and three months)", p, got)
		}
		if got := scalarOf(e, t, `SELECT count(*)::text FROM pg_inherits i JOIN pg_class c ON c.oid = i.inhrelid WHERE i.inhparent = $1::regclass AND c.relrowsecurity AND c.relforcerowsecurity`, p); got != "4" {
			t.Errorf("%s: %s partitions with ENABLE and FORCE RLS, want 4", p, got)
		}
		if got := scalarOf(e, t, `SELECT default_rows::text || state FROM partition_gate WHERE parent_table = $1`, p); got != "0open" {
			t.Errorf("%s gate row = %q, want 0open", p, got)
		}
	}
	if got := scalarOf(e, t, `SELECT relpersistence FROM pg_class WHERE oid = 'rule_chain_visits'::regclass`); got != "u" {
		t.Errorf("rule_chain_visits persistence %q, want u (UNLOGGED)", got)
	}
}

func TestU108Seeds(t *testing.T) {
	e := setup(t)
	got := column(t, e, `SELECT key || ':' || schema_version || ':' || coalesce(requires_entitlement, '-') || ':' || applicable_on::text || ':' || is_builtin FROM gate_types ORDER BY key`)
	want := []string{"comment_required:1:-:{transition}:true", "pr_merged:1:integrations_git:{transition}:true", "required_fields:1:-:{transition,create}:true", "role_in:1:-:{transition}:true"}
	if strings.Join(got, "|") != strings.Join(want, "|") {
		t.Errorf("gate_types = %v, want %v", got, want)
	}
	if n := scalarOf(e, t, `SELECT count(*)::text FROM gate_types WHERE params_schema ->> 'additionalProperties' = 'false' AND params_schema ->> 'type' = 'object'`); n != "4" {
		t.Errorf("%s gate schemas are closed objects, want 4", n)
	}
	keys := scalarOf(e, t, `SELECT string_agg(key, ',' ORDER BY position) FROM rule_templates`)
	wantKeys := "auto_assign_by_component,escalate_on_sla_breach,reopen_on_customer_reply,close_stale_waiting_on_customer,notify_on_high_priority,pr_opened_in_review,pr_merged_code_merged,parent_done_when_children_done"
	if keys != wantKeys {
		t.Errorf("rule_templates = %v", keys)
	}
	if n := scalarOf(e, t, `SELECT count(*)::text FROM rule_templates WHERE (definition ->> 'v') = '1' AND definition -> 'trigger' ->> 'type' IN ('issue_created', 'sla_breached', 'comment_added', 'schedule', 'git_pr_event', 'issue_status_changed', 'sla_warning') AND name_i18n ? 'en' AND description_i18n ? 'en'`); n != "8" {
		t.Errorf("%s well formed templates, want 8", n)
	}
}

// The registries are readable by the app role only; nothing the app does can change them.
func TestU108RegistriesAreReadOnlyForTheApp(t *testing.T) {
	e := setup(t)
	runTries(t, e, wsA, []cfgTry{
		{"read gate types", `SELECT count(*) FROM gate_types`, nil, 1, ""},
		{"read templates", `SELECT count(*) FROM rule_templates`, nil, 1, ""},
		{"insert a gate type", `INSERT INTO gate_types (key, params_schema, schema_version, message_key, applicable_on, is_builtin) VALUES ('x', '{}', 1, 'm', '{transition}', false)`, nil, 0, "42501"},
		{"update a gate type", `UPDATE gate_types SET message_key = 'x'`, nil, 0, "42501"},
		{"delete a template", `DELETE FROM rule_templates`, nil, 0, "42501"},
	})
	su := e.conn(t, "postgres", "draqen")
	for q, st := range map[string]string{
		`INSERT INTO gate_types (key, params_schema, schema_version, message_key, applicable_on, is_builtin) VALUES ('Bad', '{}', 1, 'm', '{transition}', false)`:     "23514",
		`INSERT INTO gate_types (key, params_schema, schema_version, message_key, applicable_on, is_builtin) VALUES ('ok', '{}', 1, 'm', '{bogus}', false)`:           "23514",
		`INSERT INTO gate_types (key, params_schema, schema_version, message_key, applicable_on, is_builtin) VALUES ('ok', '{}', 0, 'm', '{transition}', false)`:      "23514",
		`INSERT INTO gate_types (key, params_schema, schema_version, message_key, applicable_on, is_builtin) VALUES ('role_in', '{}', 1, 'm', '{transition}', false)`: "23505",
	} {
		if _, err := su.Exec(context.Background(), q); sqlState(err) != st {
			t.Errorf("%s: %v, want state %q", q, err, st)
		}
	}
}
