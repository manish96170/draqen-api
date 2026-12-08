-- +module: platform
-- +phase: expand
-- Owner: F00 (U110, retention half). retention_targets, retention_policies and purge_runs of data-model 06 sections 14.0 to 14.2. The git, chat and channel
-- route tables of the same unit are a separate file. Additive: nothing existing is altered.
-- retention_targets is the instance registry of retainable classes (INST-RO: no workspace_id, no RLS). It is seeded here and is the single source the
-- retention matrix test (U69) and the purge job (U67) read. Seed = the 14.1 table for every key it names (batch 55, B55-1 to B55-10) plus the keys of 24.4 that
-- 14.1 does not name. Conventions: 1 year = 365 d, 1 month = 30 d; fixed rows have min_days = max_days = default_days; default_days NULL = no age rule
-- (kept, off, or a count or window rule that the description states). Aliases of 24.4 (issues.trash, planning.trash, *_deleted, comment_tombstone_days and the
-- other F-doc aliases) are NOT seeded: they name the same class as their target. idempotency_keys and jobs are seeded per scope or state (B55-7), as two keys.
-- ALL numbers are provisional until counsel review (B50-9). Exactly seven keys are workspace-configurable (B55-5): notifications_read, audit_log,
-- deleted_items, email_raw, closed_issue_archive, identity.access_reviews, issue_events.detach. audit_payloads follows audit_log and is fixed (B55-6).
-- retention_policies holds workspace overrides only for configurable keys: the pair (target, target_configurable) is a foreign key to the registry, so a
-- row for a fixed class cannot exist, and target_configurable can only be true. deleted_items, notifications_read and email_raw are configured through
-- their settings (14.1) and get no row. A trigger keeps retention_days inside the min_days and max_days of the registry row. team_id is for
-- closed_issue_archive only (S13). The FKs team_id -> teams and updated_by_id -> users, and workspace_id -> workspaces, are added by the identity base unit
-- (F02-48): those tables do not exist yet (rule of db/migrations-order.md; OPEN item of the PR).
-- purge_runs is the run log (workspace_id NULL = instance sweep). Grants: draqen_app reads targets and reads and edits policies of its own workspace (forced
-- ws_isolation, DELETE restores the default) and only reads its own purge runs; draqen_system reads targets and policies of every workspace and writes the run
-- log (explicit policies TO draqen_system, column grants so SELECT * stays refused (the user ids and the last estimate are not readable), no DELETE). Nothing for PUBLIC or any other role. docs ddl 06 has no FK for purge_runs.policy_id,
-- target or estimate_of; none is added (OPEN item). The migration role seeds the registry; no runtime role can write it.
-- +goose Up

CREATE TABLE retention_targets (
  key text NOT NULL,
  owner_domain text NOT NULL CHECK (owner_domain IN ('01', '02', '03', '04', '05', '06')),
  default_days int,
  min_days int NOT NULL,
  max_days int NOT NULL,
  is_workspace_configurable boolean NOT NULL,
  mechanism text NOT NULL CHECK (mechanism IN ('partition_drop', 'batch_delete', 'archive')),
  class text CHECK (class IN ('S', 'M', 'L')),
  plan_limit_key text REFERENCES feature_registry (key),
  supports_importance boolean NOT NULL DEFAULT false,
  purge_fn text,
  description text,
  PRIMARY KEY (key),
  UNIQUE (key, is_workspace_configurable),
  CHECK (key = btrim(key) AND key <> ''),
  CHECK (min_days >= 0 AND max_days >= min_days),
  CHECK (default_days IS NULL OR default_days BETWEEN min_days AND max_days),
  CHECK (mechanism <> 'partition_drop' OR class IS NOT NULL),
  CHECK (class IS DISTINCT FROM 'M' OR default_days = 90)
);

CREATE TABLE retention_policies (
  id uuid NOT NULL,
  workspace_id uuid NOT NULL,
  target text NOT NULL,
  target_configurable boolean NOT NULL DEFAULT true CHECK (target_configurable),
  team_id uuid,
  retention_days int CHECK (retention_days >= 0),
  action text NOT NULL DEFAULT 'purge' CHECK (action IN ('purge', 'archive')),
  is_enabled boolean NOT NULL DEFAULT true,
  last_estimate jsonb CHECK (jsonb_typeof(last_estimate) = 'object'),
  version int NOT NULL DEFAULT 1 CHECK (version >= 1),
  updated_by_id uuid,
  created_at timestamptz NOT NULL DEFAULT now(),
  updated_at timestamptz NOT NULL DEFAULT now(),
  PRIMARY KEY (id),
  UNIQUE (workspace_id, id),
  UNIQUE NULLS NOT DISTINCT (workspace_id, target, team_id),
  FOREIGN KEY (target, target_configurable) REFERENCES retention_targets (key, is_workspace_configurable),
  CHECK (target NOT IN ('deleted_items', 'notifications_read', 'email_raw')),
  CHECK (team_id IS NULL OR target = 'closed_issue_archive'),
  CHECK (action = 'purge' OR target = 'closed_issue_archive')
);
CREATE INDEX ix_retention_policies_team_id ON retention_policies (workspace_id, team_id) WHERE team_id IS NOT NULL; -- FK support (docs ddl 06): parent delete check of teams
CREATE INDEX ix_retention_policies_target ON retention_policies (target, target_configurable); -- FK support: parent change check of retention_targets

CREATE TABLE purge_runs (
  id uuid NOT NULL,
  workspace_id uuid,
  policy_id uuid,
  target text NOT NULL,
  mode text NOT NULL CHECK (mode IN ('estimate', 'execute')),
  kind text NOT NULL DEFAULT 'age' CHECK (kind IN ('age', 'not_important')),
  status text NOT NULL DEFAULT 'queued' CHECK (status IN ('queued', 'running', 'succeeded', 'failed', 'canceled')),
  cutoff_at timestamptz NOT NULL,
  estimated_rows bigint CHECK (estimated_rows >= 0),
  rows_purged bigint CHECK (rows_purged >= 0),
  estimated_bytes bigint CHECK (estimated_bytes >= 0),
  bytes_freed bigint CHECK (bytes_freed >= 0),
  cursor jsonb CHECK (jsonb_typeof(cursor) = 'object'),
  job_id uuid,
  requested_by_id uuid,
  estimate_ack_at timestamptz,
  filter jsonb CHECK (jsonb_typeof(filter) = 'object'),
  estimate_of uuid,
  error text,
  created_at timestamptz NOT NULL DEFAULT now(),
  started_at timestamptz,
  finished_at timestamptz,
  PRIMARY KEY (id),
  UNIQUE (workspace_id, id),
  FOREIGN KEY (workspace_id, job_id) REFERENCES jobs (workspace_id, id),
  CHECK (kind = 'age' OR target IN ('notifications', 'files', 'email_messages')),
  CHECK (kind = 'age' OR workspace_id IS NOT NULL),
  CHECK (started_at IS NULL OR finished_at IS NULL OR finished_at >= started_at)
);
CREATE INDEX ix_purge_runs_target ON purge_runs (workspace_id, target, created_at DESC);
CREATE INDEX ix_purge_runs_job_id ON purge_runs (workspace_id, job_id) WHERE job_id IS NOT NULL; -- FK support (docs ddl 06): parent delete check of jobs

ALTER TABLE retention_policies ENABLE ROW LEVEL SECURITY;
ALTER TABLE retention_policies FORCE ROW LEVEL SECURITY;
CREATE POLICY ws_isolation ON retention_policies USING (workspace_id = nullif(current_setting('app.workspace_id', true), '')::uuid) WITH CHECK (workspace_id = nullif(current_setting('app.workspace_id', true), '')::uuid);
CREATE POLICY system_policy_read ON retention_policies FOR SELECT TO draqen_system USING (true);
ALTER TABLE purge_runs ENABLE ROW LEVEL SECURITY;
ALTER TABLE purge_runs FORCE ROW LEVEL SECURITY;
CREATE POLICY ws_isolation ON purge_runs USING (workspace_id = nullif(current_setting('app.workspace_id', true), '')::uuid) WITH CHECK (workspace_id = nullif(current_setting('app.workspace_id', true), '')::uuid);
CREATE POLICY system_run_read ON purge_runs FOR SELECT TO draqen_system USING (true);
CREATE POLICY system_run_insert ON purge_runs FOR INSERT TO draqen_system WITH CHECK (true);
CREATE POLICY system_run_update ON purge_runs FOR UPDATE TO draqen_system USING (true) WITH CHECK (true);

CREATE FUNCTION retention_policy_check_bounds() RETURNS trigger LANGUAGE plpgsql SET search_path = pg_catalog AS $f$
DECLARE
  lo int;
  hi int;
BEGIN
  IF NEW.retention_days IS NULL THEN
    RETURN NEW;
  END IF;
  SELECT t.min_days, t.max_days INTO lo, hi FROM public.retention_targets t WHERE t.key = NEW.target;
  IF NEW.retention_days < lo OR NEW.retention_days > hi THEN
    RAISE EXCEPTION 'retention_days % is outside % to % for target %', NEW.retention_days, lo, hi, NEW.target USING ERRCODE = 'check_violation';
  END IF;
  RETURN NEW;
END
$f$;
CREATE TRIGGER check_bounds BEFORE INSERT OR UPDATE OF retention_days, target ON retention_policies FOR EACH ROW EXECUTE FUNCTION retention_policy_check_bounds();
CREATE TRIGGER touch_updated_at BEFORE UPDATE ON retention_policies FOR EACH ROW EXECUTE FUNCTION set_updated_at();

REVOKE ALL ON retention_targets, retention_policies, purge_runs FROM PUBLIC;
REVOKE ALL ON FUNCTION retention_policy_check_bounds() FROM PUBLIC;

GRANT SELECT ON retention_targets TO draqen_app, draqen_system;
GRANT SELECT, INSERT, DELETE ON retention_policies TO draqen_app;
GRANT UPDATE (retention_days, action, is_enabled, last_estimate, version, updated_by_id, updated_at) ON retention_policies TO draqen_app;
GRANT SELECT (id, workspace_id, target, team_id, retention_days, action, is_enabled, version) ON retention_policies TO draqen_system;
GRANT SELECT ON purge_runs TO draqen_app;
GRANT SELECT (id, workspace_id, policy_id, target, mode, kind, status, cutoff_at, estimated_rows, rows_purged, estimated_bytes, bytes_freed, cursor, job_id, estimate_ack_at, filter, estimate_of, error, created_at, started_at, finished_at), INSERT ON purge_runs TO draqen_system;
GRANT UPDATE (status, estimated_rows, rows_purged, estimated_bytes, bytes_freed, cursor, job_id, estimate_ack_at, error, started_at, finished_at) ON purge_runs TO draqen_system;

INSERT INTO retention_targets (key, owner_domain, default_days, min_days, max_days, is_workspace_configurable, mechanism, class, plan_limit_key, supports_importance, description) VALUES
  ('analytics.rollups', '04', 800, 800, 800, false, 'batch_delete', NULL, NULL, false, 'Analytics rollups; covers sla_stats_daily'),
  ('api_usage_hourly', '06', 35, 35, 35, false, 'batch_delete', NULL, NULL, false, 'API usage per hour'),
  ('audit_log', '06', NULL, 30, 2555, true, 'partition_drop', 'L', 'audit.retention_days', false, 'Audit log; days by plan limit audit.retention_days; max is the longest plan value'),
  ('audit_payloads', '06', NULL, 30, 2555, false, 'partition_drop', 'L', 'audit.retention_days', false, 'Audit payloads; follows audit_log, no separate setting (B55-6)'),
  ('audit_verifications', '06', 730, 730, 730, false, 'batch_delete', NULL, NULL, false, 'Audit verification runs; 2 years'),
  ('auth.challenges', '01', 1, 1, 1, false, 'batch_delete', NULL, NULL, false, 'Auth challenges, days after expiry'),
  ('auth.refresh_tokens', '01', 30, 30, 30, false, 'batch_delete', NULL, NULL, false, 'Refresh tokens, days after expiry'),
  ('change_log', '06', 30, 30, 30, false, 'partition_drop', 'S', NULL, false, 'Change log; older clients get 410 resync_required'),
  ('channel_route_posts', '06', 180, 180, 180, false, 'batch_delete', NULL, NULL, false, 'Channel route posts'),
  ('closed_issue_archive', '02', NULL, 30, 3650, true, 'archive', NULL, NULL, false, 'Closed issues archived after N days; off by default; team scope allowed'),
  ('config.drafts', '03', 30, 30, 30, false, 'batch_delete', NULL, NULL, false, 'Config drafts'),
  ('config.field_change_backups', '03', NULL, 0, 0, false, 'batch_delete', NULL, NULL, false, 'Until the rollback window ends'),
  ('config.field_change_jobs', '03', 365, 365, 365, false, 'batch_delete', NULL, NULL, false, 'Field change jobs; 1 year'),
  ('config.status_deletion_plans', '03', 730, 730, 730, false, 'batch_delete', NULL, NULL, false, 'Status deletion plans; 2 years'),
  ('config.versions', '03', NULL, 0, 0, false, 'batch_delete', NULL, NULL, false, 'Last 50 versions plus 12 months'),
  ('consumer_inbox', '06', 2, 2, 2, false, 'partition_drop', 'S', NULL, false, 'Consumer inbox; matches the 48 hour claim window (B55-4)'),
  ('csat_response', '05', 730, 730, 730, false, 'batch_delete', NULL, NULL, false, 'CSAT responses; 2 years'),
  ('csat_survey', '05', 730, 730, 730, false, 'batch_delete', NULL, NULL, false, 'CSAT surveys; 2 years'),
  ('customer_merges', '05', 365, 365, 365, false, 'batch_delete', NULL, NULL, false, 'Customer merges; 1 year'),
  ('deleted_items', '02', 30, 1, 365, true, 'batch_delete', NULL, NULL, false, 'Trash; value read from setting issues.trash_retention_days (S13), no retention_policies row'),
  ('docs.snapshots', '04', NULL, 0, 0, false, 'batch_delete', NULL, NULL, false, 'Newest 2 snapshots'),
  ('docs.updates', '04', 1, 1, 1, false, 'batch_delete', NULL, NULL, false, 'Doc updates; 24 h after snapshot'),
  ('docs.versions', '04', NULL, 0, 0, false, 'batch_delete', NULL, NULL, false, '7 days all, 90 days daily, then monthly'),
  ('email_loop_state', '05', 1, 1, 1, false, 'batch_delete', NULL, NULL, false, 'Email loop state; 24 h'),
  ('email_messages', '05', NULL, 0, 0, false, 'batch_delete', NULL, NULL, true, 'Importance cleanup target (14.4): not_important rows only, manual purge'),
  ('email_quarantine', '05', 30, 30, 30, false, 'batch_delete', NULL, NULL, false, 'Email quarantine'),
  ('email_raw', '05', 180, 30, 3650, true, 'batch_delete', NULL, NULL, false, 'Raw email objects; value read from setting retention.email_raw_days, no retention_policies row'),
  ('email_suppressions_released', '05', 365, 365, 365, false, 'batch_delete', NULL, NULL, false, 'Released email suppressions; 1 year'),
  ('export_files', '06', 7, 7, 7, false, 'batch_delete', NULL, NULL, false, 'Export files (B55-5: fixed)'),
  ('external_refs.old_key', '02', 365, 365, 365, false, 'batch_delete', NULL, NULL, false, 'Old external reference keys, 1 year after purge'),
  ('files', '02', NULL, 0, 0, false, 'batch_delete', NULL, NULL, true, 'Importance cleanup target (14.4): not_important rows only, manual purge'),
  ('files.deleted_objects', '02', 7, 7, 7, false, 'batch_delete', NULL, NULL, false, 'Deleted file objects'),
  ('files.pending_orphans', '02', 1, 1, 1, false, 'batch_delete', NULL, NULL, false, 'Pending file orphans; 24 h'),
  ('holidays_past', '05', 1825, 1825, 1825, false, 'batch_delete', NULL, NULL, false, 'Past holidays; 5 years'),
  ('idempotency_keys', '06', 1, 1, 1, false, 'batch_delete', NULL, NULL, false, 'Idempotency keys of ordinary scopes: 24 hours (B55-7)'),
  ('idempotency_keys.system', '06', 35, 35, 35, false, 'batch_delete', NULL, NULL, false, 'Idempotency keys of scope system, limiter receipts: 35 d, 34 d age bound (B55-7)'),
  ('identity.access_requests', '01', 730, 730, 730, false, 'batch_delete', NULL, NULL, false, 'Access requests; 2 years'),
  ('identity.access_reviews', '01', 730, 730, 2555, true, 'batch_delete', NULL, NULL, false, 'Access reviews; 2 years, up to 7 years (named configurable exception)'),
  ('identity.api_keys', '01', 365, 365, 365, false, 'batch_delete', NULL, NULL, false, 'API keys; 1 year'),
  ('identity.elevations', '01', 730, 730, 730, false, 'batch_delete', NULL, NULL, false, 'Elevations; 2 years'),
  ('identity.invitations', '01', 180, 180, 180, false, 'batch_delete', NULL, NULL, false, 'Invitations'),
  ('identity.role_assignments', '01', 730, 730, 730, false, 'batch_delete', NULL, NULL, false, 'Role assignments; 2 years'),
  ('identity.sessions', '01', 90, 90, 90, false, 'batch_delete', NULL, NULL, false, 'Sessions'),
  ('identity.shares', '01', 365, 365, 365, false, 'batch_delete', NULL, NULL, false, 'Shares; 1 year'),
  ('identity.users_gc', '01', 180, 180, 180, false, 'batch_delete', NULL, NULL, false, 'User garbage collection'),
  ('identity.view_as', '01', 365, 365, 365, false, 'batch_delete', NULL, NULL, false, 'View-as sessions; 1 year'),
  ('import_logs', '06', 180, 180, 180, false, 'batch_delete', NULL, NULL, false, 'Import logs'),
  ('import_source_files', '06', 30, 30, 30, false, 'batch_delete', NULL, NULL, false, 'Import source files; days after job finish, files.purpose = import'),
  ('incoming_webhook_receipts', '06', 90, 90, 90, false, 'partition_drop', 'M', NULL, false, 'Incoming webhook receipts; fixed 90 d (B55-2)'),
  ('integration_event_receipts', '06', 90, 90, 90, false, 'partition_drop', 'M', NULL, false, 'Integration event receipts; fixed 90 d, diagnostic only (B55-3)'),
  ('issue_events.detach', '02', NULL, 30, 3650, true, 'batch_delete', NULL, NULL, false, 'Detach of old issue events; off by default (named configurable exception)'),
  ('issues.comment_bodies', '02', 30, 30, 30, false, 'batch_delete', NULL, NULL, false, 'Comment bodies, days after delete'),
  ('issues.drafts', '02', 30, 30, 30, false, 'batch_delete', NULL, NULL, false, 'Issue drafts'),
  ('issues.text_versions', '02', NULL, 0, 0, false, 'batch_delete', NULL, NULL, false, 'Text versions are thinned by age, no single day count'),
  ('issues.undo_entries', '02', 1, 1, 1, false, 'batch_delete', NULL, NULL, false, 'Undo entries; 24 h, the value behind setting issues.undo_window_hours'),
  ('jobs', '06', 1, 1, 1, false, 'batch_delete', NULL, NULL, false, 'Jobs in state succeeded or canceled: 1 d'),
  ('jobs.failed', '06', 14, 14, 14, false, 'batch_delete', NULL, NULL, false, 'Jobs in state failed or dead: 14 d'),
  ('kb.articles_trash', '04', 90, 90, 90, false, 'batch_delete', NULL, NULL, false, 'Knowledge base article trash'),
  ('kb.deflections', '04', 365, 365, 365, false, 'batch_delete', NULL, NULL, false, 'Knowledge base deflections'),
  ('kb.feedback', '04', 730, 730, 730, false, 'batch_delete', NULL, NULL, false, 'Knowledge base feedback; 2 years'),
  ('kb.search_log', '04', 180, 180, 180, false, 'batch_delete', NULL, NULL, false, 'Knowledge base search log'),
  ('mcp_usage_log', '06', 90, 90, 90, false, 'partition_drop', 'M', NULL, false, 'MCP usage log'),
  ('notification_deliveries', '06', 90, 90, 90, false, 'partition_drop', 'M', NULL, false, 'Notification deliveries'),
  ('notification_digests', '06', 90, 90, 90, false, 'batch_delete', NULL, NULL, false, 'Notification digests'),
  ('notifications', '06', NULL, 0, 0, false, 'batch_delete', NULL, NULL, true, 'Importance cleanup target (14.4): not_important rows only, manual purge'),
  ('notifications_read', '06', 60, 7, 730, true, 'batch_delete', 'L', NULL, false, 'Read notifications; value read from setting retention.notification_days (S13 pattern), no retention_policies row'),
  ('notifications_unread', '06', 365, 365, 365, false, 'partition_drop', 'L', NULL, false, 'Unread notifications; partition dropped at 13 months; keep-importance rows copied to notification_keeps first'),
  ('outbox', '06', 7, 7, 7, false, 'partition_drop', 'S', NULL, false, 'Event outbox'),
  ('planning.bi_credentials', '04', 180, 180, 180, false, 'batch_delete', NULL, NULL, false, 'Revoked BI credentials'),
  ('planning.cycle_completion_items', '04', 30, 30, 30, false, 'batch_delete', NULL, NULL, false, 'Cycle completion items'),
  ('planning.dashboard_schedule_runs', '04', 90, 90, 90, false, 'batch_delete', NULL, NULL, false, 'Dashboard schedule runs'),
  ('planning.events', '04', NULL, 0, 0, false, 'batch_delete', NULL, NULL, false, 'Kept'),
  ('planning.project_snapshots', '04', NULL, 0, 0, false, 'batch_delete', NULL, NULL, false, 'Active projects plus 2 years'),
  ('planning.recent_items', '04', 90, 90, 90, false, 'batch_delete', NULL, NULL, false, 'Recent items; 90 d and 100 rows per user'),
  ('planning.recent_searches', '04', NULL, 0, 0, false, 'batch_delete', NULL, NULL, false, '20 rows per user'),
  ('planning.report_files', '04', 30, 30, 30, false, 'batch_delete', NULL, NULL, false, 'Report files'),
  ('planning.share_links', '04', 90, 90, 90, false, 'batch_delete', NULL, NULL, false, 'Share links, days after expiry'),
  ('planning.view_subscription_seen', '04', 90, 90, 90, false, 'batch_delete', NULL, NULL, false, 'View subscription seen marks'),
  ('planning.view_versions', '04', NULL, 0, 0, false, 'batch_delete', NULL, NULL, false, '50 versions or 30 days'),
  ('reminders', '06', 90, 90, 90, false, 'batch_delete', NULL, NULL, false, 'Reminders, days after fired'),
  ('rule_delays_resolved', '06', 30, 30, 30, false, 'batch_delete', NULL, NULL, false, 'Resolved rule delays'),
  ('rule_run_actions', '06', 90, 90, 90, false, 'partition_drop', 'M', NULL, false, 'Rule run actions'),
  ('rule_runs', '06', 90, 90, 90, false, 'partition_drop', 'M', NULL, false, 'Rule runs'),
  ('rules.dry_runs', '06', 30, 30, 30, false, 'batch_delete', NULL, NULL, false, 'Dry-run rule runs; job rules.purge_dry_runs'),
  ('sla_overrides', '05', 730, 730, 730, false, 'batch_delete', NULL, NULL, false, 'SLA overrides; 2 years'),
  ('sync_errors', '06', 90, 90, 90, false, 'batch_delete', NULL, NULL, false, 'Sync errors'),
  ('sync_log', '06', 30, 30, 30, false, 'partition_drop', 'S', NULL, false, 'Sync log'),
  ('sync_tombstones', '06', 35, 35, 35, false, 'batch_delete', NULL, NULL, false, 'Sync tombstones; change_log is 30 d (B55-8)'),
  ('template_usage_daily', '05', 400, 400, 400, false, 'batch_delete', NULL, NULL, false, 'Template usage per day'),
  ('translation_cache', '06', 90, 90, 90, false, 'batch_delete', NULL, NULL, false, 'Translation cache; idle days'),
  ('usage_counters', '06', 750, 750, 750, false, 'batch_delete', NULL, NULL, false, 'Usage counters; 25 months of 30 days'),
  ('webhook_deliveries', '06', 90, 90, 90, false, 'partition_drop', 'M', NULL, false, 'Webhook delivery log; fixed 90 d (B55-1)'),
  ('webhook_event_payloads', '06', 90, 90, 90, false, 'partition_drop', 'M', NULL, false, 'Webhook event payloads; fixed 90 d (B55-1)'),
  ('workspace_addons', '06', NULL, 0, 0, false, 'batch_delete', NULL, NULL, false, 'Life of the workspace; history stays in audit logs')
ON CONFLICT (key) DO NOTHING;
