//go:build dbtest

package roles

// F00-U108: grant matrix rows of the integration, rule and gate tables (every other role, part 1).
func init() {
	matrix = append(matrix,
		want{"draqen_system", "integrations", "SELECT", "name", false},
		want{"draqen_system", "user_integration_accounts", "SELECT", "external_user_id", false},
		want{"draqen_system", "integration_event_receipts", "SELECT", "payload_sha256", false},
		want{"draqen_system", "rules", "SELECT", "definition", false},
		want{"draqen_system", "rule_scope_items", "SELECT", "scope_id", false},
		want{"draqen_system", "rule_references", "SELECT", "path", false},
		want{"draqen_system", "rule_schedules", "SELECT", "next_fire_at", false},
		want{"draqen_system", "rule_delays", "SELECT", "state", false},
		want{"draqen_system", "rule_chain_visits", "SELECT", "depth", false},
		want{"draqen_system", "rule_stats_daily", "SELECT", "runs", false},
		want{"draqen_system", "rule_templates", "SELECT", "definition", false},
		want{"draqen_system", "gate_types", "SELECT", "params_schema", false},
		want{"draqen_system", "rule_runs", "SELECT", "status", false},
		want{"draqen_system", "rule_run_actions", "SELECT", "action_type", false},
		want{"draqen_public", "integrations", "SELECT", "name", false},
		want{"draqen_public", "user_integration_accounts", "SELECT", "external_user_id", false},
		want{"draqen_public", "integration_event_receipts", "SELECT", "payload_sha256", false},
		want{"draqen_public", "rules", "SELECT", "definition", false},
		want{"draqen_public", "rule_scope_items", "SELECT", "scope_id", false},
		want{"draqen_public", "rule_references", "SELECT", "path", false},
		want{"draqen_public", "rule_schedules", "SELECT", "next_fire_at", false},
		want{"draqen_public", "rule_delays", "SELECT", "state", false},
		want{"draqen_public", "rule_chain_visits", "SELECT", "depth", false},
		want{"draqen_public", "rule_stats_daily", "SELECT", "runs", false},
		want{"draqen_public", "rule_templates", "SELECT", "definition", false},
		want{"draqen_public", "gate_types", "SELECT", "params_schema", false},
		want{"draqen_public", "rule_runs", "SELECT", "status", false},
		want{"draqen_public", "rule_run_actions", "SELECT", "action_type", false},
		want{"draqen_authn", "integrations", "SELECT", "name", false},
		want{"draqen_authn", "user_integration_accounts", "SELECT", "external_user_id", false},
		want{"draqen_authn", "integration_event_receipts", "SELECT", "payload_sha256", false},
		want{"draqen_authn", "rules", "SELECT", "definition", false},
		want{"draqen_authn", "rule_scope_items", "SELECT", "scope_id", false},
		want{"draqen_authn", "rule_references", "SELECT", "path", false},
		want{"draqen_authn", "rule_schedules", "SELECT", "next_fire_at", false},
	)
}
