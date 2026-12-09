//go:build dbtest

package roles

// F00-U108: grant matrix rows of the integration, rule and gate tables (draqen_app, part 2).
func init() {
	matrix = append(matrix,
		want{"draqen_app", "rule_schedules", "DELETE", "", true},
		want{"draqen_app", "rule_delays", "SELECT", "state", true},
		want{"draqen_app", "rule_delays", "INSERT", "", true},
		want{"draqen_app", "rule_delays", "UPDATE", "state", true},
		want{"draqen_app", "rule_delays", "UPDATE", "rule_id", false},
		want{"draqen_app", "rule_delays", "DELETE", "", true},
		want{"draqen_app", "rule_chain_visits", "SELECT", "depth", true},
		want{"draqen_app", "rule_chain_visits", "INSERT", "", true},
		want{"draqen_app", "rule_chain_visits", "UPDATE", "depth", false},
		want{"draqen_app", "rule_chain_visits", "DELETE", "", true},
		want{"draqen_app", "rule_stats_daily", "SELECT", "runs", true},
		want{"draqen_app", "rule_stats_daily", "INSERT", "", true},
		want{"draqen_app", "rule_stats_daily", "UPDATE", "runs", true},
		want{"draqen_app", "rule_stats_daily", "UPDATE", "rule_id", false},
		want{"draqen_app", "rule_stats_daily", "DELETE", "", true},
		want{"draqen_app", "rule_templates", "SELECT", "definition", true},
		want{"draqen_app", "rule_templates", "INSERT", "", false},
		want{"draqen_app", "rule_templates", "UPDATE", "definition", false},
		want{"draqen_app", "rule_templates", "DELETE", "", false},
		want{"draqen_app", "gate_types", "SELECT", "params_schema", true},
		want{"draqen_app", "gate_types", "INSERT", "", false},
		want{"draqen_app", "gate_types", "UPDATE", "params_schema", false},
		want{"draqen_app", "gate_types", "DELETE", "", false},
		want{"draqen_app", "rule_runs", "SELECT", "status", true},
		want{"draqen_app", "rule_runs", "INSERT", "", true},
		want{"draqen_app", "rule_runs", "UPDATE", "status", true},
		want{"draqen_app", "rule_runs", "UPDATE", "rule_id", false},
		want{"draqen_app", "rule_runs", "DELETE", "", true},
		want{"draqen_app", "rule_run_actions", "SELECT", "action_type", true},
		want{"draqen_app", "rule_run_actions", "INSERT", "", true},
		want{"draqen_app", "rule_run_actions", "UPDATE", "action_type", false},
		want{"draqen_app", "rule_run_actions", "DELETE", "", true},
	)
}
