package audit_test

// The retention matrix of F00-U69, typed from data-model 06 sections 14.1 and 24.4 and batch 55 (B55-1 to B55-10); nothing here is read or copied from the
// migration. Numbers are provisional until counsel review (B50-9). One year is 365 days. nil days = no age rule (off, kept, or a count or window rule).
func ptr[T any](v T) *T { return &v }

type want struct {
	key          string
	days         *int
	min, max     int
	configurable bool
	mechanism    string
	class        *string // the tier of 14.3: S short, M medium (90 d), L long
	planKey      *string
	importance   bool // eligible for the "not important" purge of 14.4
}

const pd, bd, ar = "partition_drop", "batch_delete", "archive"

// classes: every key that 14.1 names, plus the three named exceptions of B55-5 that 24.4 names, with their exact values.
var classes = []want{
	{"audit_log", nil, 30, 2555, true, pd, ptr("L"), ptr("audit.retention_days"), false},
	{"audit_payloads", nil, 30, 2555, false, pd, ptr("L"), ptr("audit.retention_days"), false}, // follows audit_log, no second setting (B55-6)
	{"audit_verifications", ptr(730), 730, 730, false, bd, nil, nil, false},
	{"change_log", ptr(30), 30, 30, false, pd, ptr("S"), nil, false},
	{"channel_route_posts", ptr(180), 180, 180, false, bd, nil, nil, false},
	{"closed_issue_archive", nil, 30, 3650, true, ar, nil, nil, false},
	{"consumer_inbox", ptr(2), 2, 2, false, pd, ptr("S"), nil, false},
	{"deleted_items", ptr(30), 1, 365, true, bd, nil, nil, false},
	{"email_raw", ptr(180), 30, 3650, true, bd, nil, nil, false},
	{"export_files", ptr(7), 7, 7, false, bd, nil, nil, false},
	{"identity.access_reviews", ptr(730), 730, 2555, true, bd, nil, nil, false},
	{"idempotency_keys", ptr(1), 1, 1, false, bd, nil, nil, false},
	{"idempotency_keys.system", ptr(35), 35, 35, false, bd, nil, nil, false},
	{"import_logs", ptr(180), 180, 180, false, bd, nil, nil, false},
	{"import_source_files", ptr(30), 30, 30, false, bd, nil, nil, false},
	{"incoming_webhook_receipts", ptr(90), 90, 90, false, pd, ptr("M"), nil, false},
	{"integration_event_receipts", ptr(90), 90, 90, false, pd, ptr("M"), nil, false},
	{"issue_events.detach", nil, 30, 3650, true, bd, nil, nil, false},
	{"mcp_usage_log", ptr(90), 90, 90, false, pd, ptr("M"), nil, false},
	{"notification_deliveries", ptr(90), 90, 90, false, pd, ptr("M"), nil, false},
	{"notifications_read", ptr(60), 7, 730, true, bd, ptr("L"), nil, false},
	{"notifications_unread", ptr(365), 365, 365, false, pd, ptr("L"), nil, false},
	{"outbox", ptr(7), 7, 7, false, pd, ptr("S"), nil, false},
	{"rule_run_actions", ptr(90), 90, 90, false, pd, ptr("M"), nil, false},
	{"rule_runs", ptr(90), 90, 90, false, pd, ptr("M"), nil, false},
	{"sync_errors", ptr(90), 90, 90, false, bd, nil, nil, false},
	{"sync_log", ptr(30), 30, 30, false, pd, ptr("S"), nil, false},
	{"sync_tombstones", ptr(35), 35, 35, false, bd, nil, nil, false},
	{"translation_cache", ptr(90), 90, 90, false, bd, nil, nil, false},
	{"webhook_deliveries", ptr(90), 90, 90, false, pd, ptr("M"), nil, false},
	{"webhook_event_payloads", ptr(90), 90, 90, false, pd, ptr("M"), nil, false},
	// the three classes of the "not important" purge (14.4): the only keys with supports_importance
	{"email_messages", nil, 0, 0, false, bd, nil, nil, true},
	{"files", nil, 0, 0, false, bd, nil, nil, true},
	{"notifications", nil, 0, 0, false, bd, nil, nil, true},
}

// fixedOthers are the remaining keys of 24.4: each is a fixed system rule (S), never workspace-configurable, no importance purge. Their values are
// pinned by the U110 oracle in tests/roles; here only that each exists and is fixed, so a class added to the seed without a decision here fails.
var fixedOthers = []string{"analytics.rollups", "api_usage_hourly", "auth.challenges", "auth.refresh_tokens", "config.drafts", "config.field_change_backups",
	"config.field_change_jobs", "config.status_deletion_plans", "config.versions", "csat_response", "csat_survey", "customer_merges", "docs.snapshots", "docs.updates",
	"docs.versions", "email_loop_state", "email_quarantine", "email_suppressions_released", "external_refs.old_key", "files.deleted_objects", "files.pending_orphans",
	"holidays_past", "identity.access_requests", "identity.api_keys", "identity.elevations", "identity.invitations", "identity.role_assignments", "identity.sessions",
	"identity.shares", "identity.users_gc", "identity.view_as", "issues.comment_bodies", "issues.drafts", "issues.text_versions", "issues.undo_entries", "jobs",
	"jobs.failed", "kb.articles_trash", "kb.deflections", "kb.feedback", "kb.search_log", "notification_digests", "planning.bi_credentials",
	"planning.cycle_completion_items", "planning.dashboard_schedule_runs", "planning.events", "planning.project_snapshots", "planning.recent_items",
	"planning.recent_searches", "planning.report_files", "planning.share_links", "planning.view_subscription_seen", "planning.view_versions", "reminders",
	"rule_delays_resolved", "rules.dry_runs", "sla_overrides", "template_usage_daily", "usage_counters", "workspace_addons"}

// configurable is B55-5: the only workspace-configurable keys. audit_payloads is not among them; it follows audit_log.
var configurable = []string{"audit_log", "closed_issue_archive", "deleted_items", "email_raw", "identity.access_reviews", "issue_events.detach", "notifications_read"}

// absent are keys the decisions removed (B55-1, B55-6): they must exist nowhere in the registry.
var absent = []string{"audit.payload_days", "webhook_payload_days", "audit_payloads.days", "webhook_deliveries.payload_days"}
