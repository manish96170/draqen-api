//go:build dbtest

package roles

// F00-U108: grant matrix rows of the integration, rule and gate tables (every other role, part 2).
func init() {
	matrix = append(matrix,
		want{"draqen_authn", "rule_delays", "SELECT", "state", false},
		want{"draqen_authn", "rule_chain_visits", "SELECT", "depth", false},
		want{"draqen_authn", "rule_stats_daily", "SELECT", "runs", false},
		want{"draqen_authn", "rule_templates", "SELECT", "definition", false},
		want{"draqen_authn", "gate_types", "SELECT", "params_schema", false},
		want{"draqen_authn", "rule_runs", "SELECT", "status", false},
		want{"draqen_authn", "rule_run_actions", "SELECT", "action_type", false},
		want{"draqen_reporting", "integrations", "SELECT", "name", false},
		want{"draqen_reporting", "user_integration_accounts", "SELECT", "external_user_id", false},
		want{"draqen_reporting", "integration_event_receipts", "SELECT", "payload_sha256", false},
		want{"draqen_reporting", "rules", "SELECT", "definition", false},
		want{"draqen_reporting", "rule_scope_items", "SELECT", "scope_id", false},
		want{"draqen_reporting", "rule_references", "SELECT", "path", false},
		want{"draqen_reporting", "rule_schedules", "SELECT", "next_fire_at", false},
		want{"draqen_reporting", "rule_delays", "SELECT", "state", false},
		want{"draqen_reporting", "rule_chain_visits", "SELECT", "depth", false},
		want{"draqen_reporting", "rule_stats_daily", "SELECT", "runs", false},
		want{"draqen_reporting", "rule_templates", "SELECT", "definition", false},
		want{"draqen_reporting", "gate_types", "SELECT", "params_schema", false},
		want{"draqen_reporting", "rule_runs", "SELECT", "status", false},
		want{"draqen_reporting", "rule_run_actions", "SELECT", "action_type", false},
		want{"draqen_worker", "integrations", "SELECT", "name", false},
		want{"draqen_worker", "user_integration_accounts", "SELECT", "external_user_id", false},
		want{"draqen_worker", "integration_event_receipts", "SELECT", "payload_sha256", false},
		want{"draqen_worker", "rules", "SELECT", "definition", false},
		want{"draqen_worker", "rule_scope_items", "SELECT", "scope_id", false},
		want{"draqen_worker", "rule_references", "SELECT", "path", false},
		want{"draqen_worker", "rule_schedules", "SELECT", "next_fire_at", false},
		want{"draqen_worker", "rule_delays", "SELECT", "state", false},
		want{"draqen_worker", "rule_chain_visits", "SELECT", "depth", false},
		want{"draqen_worker", "rule_stats_daily", "SELECT", "runs", false},
		want{"draqen_worker", "rule_templates", "SELECT", "definition", false},
		want{"draqen_worker", "gate_types", "SELECT", "params_schema", false},
		want{"draqen_worker", "rule_runs", "SELECT", "status", false},
		want{"draqen_worker", "rule_run_actions", "SELECT", "action_type", false},
	)
}
