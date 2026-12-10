-- +module: issues
-- +phase: expand
-- +notx
-- Owner: F04 (F04-U50, data-model 02 section 11 step 008, with the index requests of step 015). The indexes of issues of 3.6.1, created CONCURRENTLY outside a transaction (the
-- table is empty on a first install, so the order matters only for upgrades). 57 btree and 3 gin indexes: items 1 to 13, 15, 17 to 19, 21 to 34, 36 to 40, 42 to 45; items 14, 16, 20 and
-- 41 moved to issue_support (DEC-4) and are in the issues file; item 28 is the replacement ix_issues_status (workspace_id, status_id, issue_type_id; issue_type_id is a key column and not INCLUDEd because migrationlint reads INCLUDE as a call), the plain (status_id)
-- index of the earlier text is not created. The FK-support indexes of project_id, milestone_id, cycle_id and security_level_id of the DB fix pass are not repeated: ix_issues_project_sort,
-- ix_issues_milestone, ix_issues_cycle_sort and ix_issues_security start with (workspace_id, that column). LIVE is deleted_at IS NULL AND archived_at IS NULL.
-- ix_issues_title_trgm needs pg_trgm (created by the first file of module identity); it is kept for duplicate hints and fuzzy key lookups, not for title search (3.6.1 item 33).
-- Every statement is IF NOT EXISTS so a re-run after a partial failure finishes the list; an invalid index left by an interrupted run must be dropped by a person.
-- +goose Up
CREATE INDEX CONCURRENTLY IF NOT EXISTS ix_issues_team_manual ON issues (team_id, sort_key, id) WHERE deleted_at IS NULL AND archived_at IS NULL;
CREATE INDEX CONCURRENTLY IF NOT EXISTS ix_issues_team_prio ON issues (team_id, priority_sort, updated_at DESC, id DESC) WHERE deleted_at IS NULL AND archived_at IS NULL;
CREATE INDEX CONCURRENTLY IF NOT EXISTS ix_issues_team_updated ON issues (team_id, updated_at DESC, id DESC) WHERE deleted_at IS NULL AND archived_at IS NULL;
CREATE INDEX CONCURRENTLY IF NOT EXISTS ix_issues_team_created ON issues (team_id, created_at DESC, id DESC) WHERE deleted_at IS NULL AND archived_at IS NULL;
CREATE INDEX CONCURRENTLY IF NOT EXISTS ix_issues_team_due ON issues (team_id, due_date, id) WHERE deleted_at IS NULL AND archived_at IS NULL AND due_date IS NOT NULL;
CREATE INDEX CONCURRENTLY IF NOT EXISTS ix_issues_team_status_manual ON issues (team_id, status_id, sort_key, id) WHERE deleted_at IS NULL AND archived_at IS NULL;
CREATE INDEX CONCURRENTLY IF NOT EXISTS ix_issues_team_status_prio ON issues (team_id, status_id, priority_sort, updated_at DESC, id DESC) WHERE deleted_at IS NULL AND archived_at IS NULL;
CREATE INDEX CONCURRENTLY IF NOT EXISTS ix_issues_team_active_prio ON issues (team_id, priority_sort, updated_at DESC, id DESC) WHERE deleted_at IS NULL AND archived_at IS NULL AND status_category IN ('unstarted', 'started');
CREATE INDEX CONCURRENTLY IF NOT EXISTS ix_issues_team_active_manual ON issues (team_id, sort_key, id) WHERE deleted_at IS NULL AND archived_at IS NULL AND status_category IN ('unstarted', 'started');
CREATE INDEX CONCURRENTLY IF NOT EXISTS ix_issues_team_backlog_prio ON issues (team_id, priority_sort, updated_at DESC, id DESC) WHERE deleted_at IS NULL AND archived_at IS NULL AND status_category = 'backlog';
CREATE INDEX CONCURRENTLY IF NOT EXISTS ix_issues_team_backlog_manual ON issues (team_id, sort_key, id) WHERE deleted_at IS NULL AND archived_at IS NULL AND status_category = 'backlog';
CREATE INDEX CONCURRENTLY IF NOT EXISTS ix_issues_team_triage_queue ON issues (team_id, triage_entered_at, id) WHERE deleted_at IS NULL AND triage_state = 'pending';
CREATE INDEX CONCURRENTLY IF NOT EXISTS ix_issues_triage_snooze ON issues (triage_snoozed_until) WHERE triage_state = 'snoozed';
CREATE INDEX CONCURRENTLY IF NOT EXISTS ix_issues_team_support_updated ON issues (team_id, updated_at DESC, id DESC) WHERE deleted_at IS NULL AND archived_at IS NULL AND is_support_item;
CREATE INDEX CONCURRENTLY IF NOT EXISTS ix_issues_ws_updated ON issues (workspace_id, updated_at DESC, id DESC) WHERE deleted_at IS NULL AND archived_at IS NULL;
CREATE INDEX CONCURRENTLY IF NOT EXISTS ix_issues_ws_prio ON issues (workspace_id, priority_sort, updated_at DESC, id DESC) WHERE deleted_at IS NULL AND archived_at IS NULL;
CREATE INDEX CONCURRENTLY IF NOT EXISTS ix_issues_ws_due_open ON issues (workspace_id, due_date, id) WHERE deleted_at IS NULL AND archived_at IS NULL AND due_date IS NOT NULL AND completed_at IS NULL AND canceled_at IS NULL;
CREATE INDEX CONCURRENTLY IF NOT EXISTS ix_issues_creator ON issues (workspace_id, created_by_id, created_at DESC, id DESC) WHERE deleted_at IS NULL AND archived_at IS NULL AND created_by_id IS NOT NULL;
CREATE INDEX CONCURRENTLY IF NOT EXISTS ix_issues_reporter ON issues (workspace_id, reporter_id, created_at DESC, id DESC) WHERE deleted_at IS NULL AND archived_at IS NULL;
CREATE INDEX CONCURRENTLY IF NOT EXISTS ix_issues_cust_own ON issues (workspace_id, reporter_id, updated_at DESC, id DESC) WHERE deleted_at IS NULL AND visibility = 'customer_shared';
CREATE INDEX CONCURRENTLY IF NOT EXISTS ix_issues_assignee ON issues (workspace_id, assignee_id, updated_at DESC, id DESC) WHERE deleted_at IS NULL AND archived_at IS NULL AND completed_at IS NULL AND canceled_at IS NULL;
CREATE INDEX CONCURRENTLY IF NOT EXISTS ix_issues_parent ON issues (parent_id, sort_key, id) WHERE parent_id IS NOT NULL AND deleted_at IS NULL;
CREATE INDEX CONCURRENTLY IF NOT EXISTS ix_issues_project_sort ON issues (workspace_id, project_id, sort_key, id) WHERE deleted_at IS NULL AND project_id IS NOT NULL;
CREATE INDEX CONCURRENTLY IF NOT EXISTS ix_issues_project_prio ON issues (project_id, priority_sort, updated_at DESC, id DESC) WHERE deleted_at IS NULL AND archived_at IS NULL AND project_id IS NOT NULL;
CREATE INDEX CONCURRENTLY IF NOT EXISTS ix_issues_project_cat ON issues (workspace_id, project_id, status_category) WHERE deleted_at IS NULL AND project_id IS NOT NULL;
CREATE INDEX CONCURRENTLY IF NOT EXISTS ix_issues_milestone ON issues (workspace_id, milestone_id, sort_key, id) WHERE milestone_id IS NOT NULL AND deleted_at IS NULL;
CREATE INDEX CONCURRENTLY IF NOT EXISTS ix_issues_cycle_sort ON issues (workspace_id, cycle_id, sort_key, id) WHERE deleted_at IS NULL AND cycle_id IS NOT NULL;
CREATE INDEX CONCURRENTLY IF NOT EXISTS ix_issues_cycle_prio ON issues (cycle_id, priority_sort, updated_at DESC, id DESC) WHERE deleted_at IS NULL AND archived_at IS NULL AND cycle_id IS NOT NULL;
CREATE INDEX CONCURRENTLY IF NOT EXISTS ix_issues_cycle_status ON issues (workspace_id, cycle_id, status_id) WHERE deleted_at IS NULL AND cycle_id IS NOT NULL;
CREATE INDEX CONCURRENTLY IF NOT EXISTS ix_issues_team_cat ON issues (workspace_id, team_id, status_category) WHERE deleted_at IS NULL;
CREATE INDEX CONCURRENTLY IF NOT EXISTS ix_issues_cust_org ON issues (workspace_id, customer_id, updated_at DESC, id DESC) WHERE deleted_at IS NULL AND visibility = 'customer_shared';
CREATE INDEX CONCURRENTLY IF NOT EXISTS ix_issues_customer ON issues (customer_id, updated_at DESC, id DESC) WHERE deleted_at IS NULL AND archived_at IS NULL AND customer_id IS NOT NULL;
CREATE INDEX CONCURRENTLY IF NOT EXISTS ix_issues_contact ON issues (requester_contact_id) WHERE requester_contact_id IS NOT NULL;
CREATE INDEX CONCURRENTLY IF NOT EXISTS ix_issues_merged_into ON issues (merged_into_issue_id) WHERE merged_into_issue_id IS NOT NULL;
CREATE INDEX CONCURRENTLY IF NOT EXISTS ix_issues_type ON issues (issue_type_id);
CREATE INDEX CONCURRENTLY IF NOT EXISTS ix_issues_status ON issues (workspace_id, status_id, issue_type_id);
CREATE INDEX CONCURRENTLY IF NOT EXISTS ix_issues_resolution ON issues (resolution_id) WHERE resolution_id IS NOT NULL;
CREATE INDEX CONCURRENTLY IF NOT EXISTS ix_issues_import_job ON issues (import_job_id) WHERE import_job_id IS NOT NULL;
CREATE INDEX CONCURRENTLY IF NOT EXISTS ix_issues_intake_source ON issues (intake_source_id) WHERE intake_source_id IS NOT NULL;
CREATE INDEX CONCURRENTLY IF NOT EXISTS ix_issues_triaged_by ON issues (workspace_id, triaged_by_id) WHERE triaged_by_id IS NOT NULL;
CREATE INDEX CONCURRENTLY IF NOT EXISTS ix_issues_ws_updated_asc ON issues (workspace_id, updated_at, id) WHERE deleted_at IS NULL;
CREATE INDEX CONCURRENTLY IF NOT EXISTS ix_issues_origin ON issues (workspace_id, origin_source, id) WHERE origin <> 'native';
CREATE INDEX CONCURRENTLY IF NOT EXISTS ix_issues_archived ON issues (team_id, archived_at DESC) WHERE archived_at IS NOT NULL AND deleted_at IS NULL;
CREATE INDEX CONCURRENTLY IF NOT EXISTS ix_issues_trash ON issues (workspace_id, deleted_at) WHERE deleted_at IS NOT NULL;
CREATE INDEX CONCURRENTLY IF NOT EXISTS ix_issues_key_prefix ON issues (team_id, (number::text) text_pattern_ops);
CREATE INDEX CONCURRENTLY IF NOT EXISTS ix_issues_security ON issues (workspace_id, security_level_id) WHERE security_level_id IS NOT NULL;
CREATE INDEX CONCURRENTLY IF NOT EXISTS ix_issues_security_team ON issues (workspace_id, team_id, security_level_id) WHERE security_level_id IS NOT NULL AND deleted_at IS NULL;
CREATE INDEX CONCURRENTLY IF NOT EXISTS ix_issues_ws_created ON issues (workspace_id, created_at DESC, id DESC) WHERE deleted_at IS NULL AND archived_at IS NULL;
CREATE INDEX CONCURRENTLY IF NOT EXISTS ix_issues_ws_completed ON issues (workspace_id, completed_at DESC, id DESC) WHERE deleted_at IS NULL AND archived_at IS NULL AND completed_at IS NOT NULL;
CREATE INDEX CONCURRENTLY IF NOT EXISTS ix_issues_team_triage_snoozed ON issues (team_id, triage_snoozed_until, id) WHERE deleted_at IS NULL AND triage_state = 'snoozed';
CREATE INDEX CONCURRENTLY IF NOT EXISTS ix_issues_team_triaged ON issues (team_id, triaged_at DESC, id DESC) WHERE deleted_at IS NULL AND triage_state IN ('accepted', 'declined', 'duplicate');
CREATE INDEX CONCURRENTLY IF NOT EXISTS ix_issues_team_backlog ON issues (workspace_id, team_id, sort_key, id) WHERE deleted_at IS NULL AND archived_at IS NULL AND cycle_id IS NULL AND status_category IN ('triage', 'backlog', 'unstarted');
CREATE INDEX CONCURRENTLY IF NOT EXISTS ix_issues_cust_cat ON issues (workspace_id, customer_id, status_category) WHERE deleted_at IS NULL AND customer_id IS NOT NULL;
CREATE INDEX CONCURRENTLY IF NOT EXISTS ix_issues_started_age ON issues (workspace_id, team_id, started_at) WHERE status_category = 'started' AND deleted_at IS NULL AND archived_at IS NULL;
CREATE INDEX CONCURRENTLY IF NOT EXISTS ix_issues_team_status_updated ON issues (team_id, status_id, updated_at DESC, id DESC) WHERE deleted_at IS NULL AND archived_at IS NULL;
CREATE INDEX CONCURRENTLY IF NOT EXISTS ix_issues_team_assignee_updated ON issues (team_id, assignee_id, updated_at DESC, id DESC) WHERE deleted_at IS NULL AND archived_at IS NULL AND assignee_id IS NOT NULL;
CREATE INDEX CONCURRENTLY IF NOT EXISTS ix_issues_ws_sync ON issues (workspace_id, sync_id) WHERE deleted_at IS NULL AND archived_at IS NULL;
CREATE INDEX CONCURRENTLY IF NOT EXISTS ix_issues_search ON issues USING gin (search) WHERE deleted_at IS NULL;
CREATE INDEX CONCURRENTLY IF NOT EXISTS ix_issues_title_trgm ON issues USING gin (title_text gin_trgm_ops) WHERE deleted_at IS NULL;
CREATE INDEX CONCURRENTLY IF NOT EXISTS ix_issues_custom ON issues USING gin (custom jsonb_path_ops) WHERE deleted_at IS NULL;
