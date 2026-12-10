-- +module: issues
-- +phase: expand
-- Owner: F04 (F04-U50, data-model 02 section 11 step 006). issue_events (3.24): the append-only activity log, PARTITION BY RANGE (created_at), monthly, retention class L.
-- Rule H of the base migration design note: the owning module registers its partitioned table, but no month is written into a base file. This file creates the parent, its
-- DEFAULT partition (ENABLE and FORCE RLS, grants of the parent), registers the DEFAULT partition in partition_registry and adds the partition_gate row. The monthly partitions
-- (the current month and three more) are made by the U67 creator on the first run of migrate up. OPEN items of the PR: (1) the creator reads only tables that already have
-- one bounded partition in partition_registry (internal/platform/partitions Load), so it does not pick up a table that has only its DEFAULT partition; (2) the two
-- default-guard triggers (partition_default_count, partition_default_truncate) are attached here with the lend-and-take-back windows of 20261210020400: migrationlint lists this file
-- (roleswitch.go guardLendFile, one added condition) because CREATE TRIGGER needs EXECUTE on ops.partition_default_guard(), which only draqen_definer holds.
-- Keys: PRIMARY KEY (created_at, id) as the data model documents; UNIQUE (workspace_id, id, created_at) is the tenant key migrationlint requires on a partitioned table.
-- No foreign key on issue_id, team_id, actor or subject (events outlive the rows they describe, 3.24) and none to workspaces (the log is purged by partition, not by cascade).
-- sync_id has no default: the writer passes the value allocated by ops.next_sync_id in the same transaction (lock order step 8). Indexes are created on the parent (local to each partition).
-- Grants (draqen_app only): SELECT and INSERT; UPDATE and DELETE are never granted and are revoked by name so the append-only rule is visible in the file. Only the partition job
-- (the table owner) detaches or drops a partition. The restrictive guard (member_type internal or visibility customer) is in the rls file.
-- +goose Up
CREATE TABLE issue_events (
  id uuid NOT NULL,
  created_at timestamptz NOT NULL DEFAULT now(),
  workspace_id uuid NOT NULL,
  issue_id uuid NOT NULL,
  team_id uuid,
  type text NOT NULL,
  payload jsonb NOT NULL DEFAULT '{"v":1}',
  updated_from jsonb,
  actor_type text NOT NULL,
  actor_id uuid,
  on_behalf_of_user_id uuid,
  origin jsonb,
  origin_tag text,
  chain_id uuid,
  chain_depth smallint NOT NULL DEFAULT 0,
  source text NOT NULL DEFAULT 'ui',
  change_group_id uuid NOT NULL,
  request_id text,
  rule_run_id uuid,
  seq smallint NOT NULL DEFAULT 0,
  sync_id bigint NOT NULL,
  subject_type text,
  subject_id uuid,
  visibility text NOT NULL DEFAULT 'internal',
  PRIMARY KEY (created_at, id),
  UNIQUE (workspace_id, id, created_at),
  CHECK (pg_column_size(payload) < 16384),
  CHECK (actor_type IN ('user', 'api_key', 'app', 'rule', 'loop', 'integration', 'sync', 'import', 'system', 'share_link')),
  CHECK (chain_depth BETWEEN 0 AND 20),
  CHECK (source IN ('ui', 'api', 'email', 'slack', 'teams', 'portal', 'git', 'rule', 'loop', 'import', 'sync', 'convert', 'template', 'macro', 'system')),
  CHECK (subject_type IS NULL OR subject_type IN ('comment', 'attachment', 'worklog', 'checklist_item', 'relation', 'label', 'component', 'subscriber', 'reaction')),
  CHECK (visibility IN ('internal', 'customer'))
) PARTITION BY RANGE (created_at);
CREATE INDEX ix_issue_events_issue ON issue_events (issue_id, created_at DESC, id DESC);
CREATE INDEX ix_issue_events_sync ON issue_events (workspace_id, sync_id, seq);
CREATE INDEX ix_issue_events_type ON issue_events (workspace_id, type, created_at DESC);
CREATE INDEX ix_issue_events_team ON issue_events (workspace_id, team_id, created_at) WHERE team_id IS NOT NULL;
CREATE INDEX ix_issue_events_actor_issue ON issue_events (workspace_id, actor_id, created_at DESC) WHERE actor_type = 'user';
CREATE INDEX ix_issue_events_change_group ON issue_events (change_group_id);
CREATE INDEX ix_issue_events_chain ON issue_events (chain_id) WHERE chain_id IS NOT NULL;

CREATE TABLE issue_events_default PARTITION OF issue_events DEFAULT;
INSERT INTO partition_registry (partition_name, parent_table, class, range_from, range_to) VALUES ('issue_events_default', 'issue_events', 'L', '-infinity', 'infinity');
INSERT INTO partition_gate (parent_table, default_rows) VALUES ('issue_events', 0);
SET LOCAL ROLE draqen_definer;
GRANT EXECUTE ON FUNCTION ops.partition_default_guard() TO SESSION_USER;
RESET ROLE;
CREATE TRIGGER partition_default_count AFTER INSERT OR DELETE ON issue_events_default FOR EACH ROW EXECUTE FUNCTION ops.partition_default_guard('issue_events');
CREATE TRIGGER partition_default_truncate AFTER TRUNCATE ON issue_events_default FOR EACH STATEMENT EXECUTE FUNCTION ops.partition_default_guard('issue_events');
SET LOCAL ROLE draqen_definer;
REVOKE EXECUTE ON FUNCTION ops.partition_default_guard() FROM SESSION_USER;
RESET ROLE;
ALTER TABLE issue_events_default ENABLE ROW LEVEL SECURITY;
ALTER TABLE issue_events_default FORCE ROW LEVEL SECURITY;

REVOKE ALL ON issue_events, issue_events_default FROM PUBLIC;
GRANT SELECT, INSERT ON issue_events, issue_events_default TO draqen_app;
REVOKE UPDATE, DELETE ON issue_events, issue_events_default FROM draqen_app;
