//go:build dbtest

package roles

// F00-U108: grant matrix rows of the integration, rule and gate tables (draqen_app, part 1).
func init() {
	matrix = append(matrix,
		want{"draqen_app", "integrations", "SELECT", "name", true},
		want{"draqen_app", "integrations", "INSERT", "", true},
		want{"draqen_app", "integrations", "UPDATE", "status", true},
		want{"draqen_app", "integrations", "UPDATE", "workspace_id", false},
		want{"draqen_app", "integrations", "DELETE", "", false},
		want{"draqen_app", "user_integration_accounts", "SELECT", "external_user_id", true},
		want{"draqen_app", "user_integration_accounts", "INSERT", "", true},
		want{"draqen_app", "user_integration_accounts", "UPDATE", "status", true},
		want{"draqen_app", "user_integration_accounts", "UPDATE", "integration_id", false},
		want{"draqen_app", "user_integration_accounts", "DELETE", "", true},
		want{"draqen_app", "integration_event_receipts", "SELECT", "payload_sha256", true},
		want{"draqen_app", "integration_event_receipts", "INSERT", "", true},
		want{"draqen_app", "integration_event_receipts", "UPDATE", "status", true},
		want{"draqen_app", "integration_event_receipts", "UPDATE", "workspace_id", false},
		want{"draqen_app", "integration_event_receipts", "DELETE", "", false},
		want{"draqen_app", "rules", "SELECT", "definition", true},
		want{"draqen_app", "rules", "INSERT", "", true},
		want{"draqen_app", "rules", "UPDATE", "is_enabled", true},
		want{"draqen_app", "rules", "UPDATE", "workspace_id", false},
		want{"draqen_app", "rules", "DELETE", "", true},
		want{"draqen_app", "rule_scope_items", "SELECT", "scope_id", true},
		want{"draqen_app", "rule_scope_items", "INSERT", "", true},
		want{"draqen_app", "rule_scope_items", "UPDATE", "scope_id", false},
		want{"draqen_app", "rule_scope_items", "DELETE", "", true},
		want{"draqen_app", "rule_references", "SELECT", "path", true},
		want{"draqen_app", "rule_references", "INSERT", "", true},
		want{"draqen_app", "rule_references", "UPDATE", "path", false},
		want{"draqen_app", "rule_references", "DELETE", "", true},
		want{"draqen_app", "rule_schedules", "SELECT", "next_fire_at", true},
		want{"draqen_app", "rule_schedules", "INSERT", "", true},
		want{"draqen_app", "rule_schedules", "UPDATE", "next_fire_at", true},
		want{"draqen_app", "rule_schedules", "UPDATE", "rule_id", false},
	)
}
