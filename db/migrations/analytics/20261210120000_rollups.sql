-- +module: analytics
-- +phase: expand
-- Owner: F23 module (analytics), written by F10 (F10-92, data-model 04 section 19 step 12 and 13a). The rollup tables of section 12: daily_issue_stats (12.1), daily_issue_stats_team (12.2),
-- daily_issue_stats_by_label (12.3), daily_issue_stats_by_customer (12.4), sla_stats_daily (12.5), daily_time_stats (12.6), analytics_watermarks (12.7), analytics_cache (12.9, UNLOGGED) and
-- daily_issue_level_counts (12.10), each with the security level dimension of step 13a (security_level_id, NIL for unrestricted) in the key from the start, so the contract step of 13a is not needed.
-- Partitioned (monthly by stat_date, rule H of the base migrations note: parent, DEFAULT partition with guards, registry and gate rows; the U67 creator makes the months): daily_issue_stats,
-- sla_stats_daily, daily_time_stats, daily_issue_level_counts. The three coarse rollups, the watermarks and the cache are not partitioned (the data model does not say so).
-- Surrogate keys: every rollup keeps its documented key and gets id (gen_random_uuid() default, never read) for the tenant key UNIQUE (workspace_id, id[, stat_date]) of migrationlint.
-- No foreign key to a dimension table by design (rollup rows outlive the rows they count); workspace_id references workspaces with ON DELETE CASCADE.
-- Writers: the rollup job role draqen_rollup is the sole writer (SELECT, INSERT, UPDATE, DELETE; the tenant policy applies, the GUC is set per batch); draqen_app reads (SELECT) and never writes
-- (INSERT, UPDATE, DELETE revoked by name); analytics_cache is written by draqen_app (the API stores computed widget results). draqen_rollup also reads and writes analytics_watermarks.
-- analytics_health: a security_invoker view over the watermarks (rollup freshness per workspace). The reporting schema and its views are in the next file.
-- +goose Up
CREATE TABLE daily_issue_stats (
  id uuid NOT NULL DEFAULT gen_random_uuid(),
  workspace_id uuid NOT NULL,
  stat_date date NOT NULL,
  team_id uuid NOT NULL,
  project_id uuid NOT NULL DEFAULT '00000000-0000-0000-0000-000000000000',
  assignee_id uuid NOT NULL DEFAULT '00000000-0000-0000-0000-000000000000',
  issue_type_id uuid NOT NULL,
  priority smallint NOT NULL CHECK (priority BETWEEN 0 AND 4),
  status_id uuid NOT NULL,
  security_level_id uuid NOT NULL DEFAULT '00000000-0000-0000-0000-000000000000',
  status_category text NOT NULL CHECK (status_category IN ('triage', 'backlog', 'unstarted', 'started', 'completed', 'canceled')),
  stock_count int NOT NULL DEFAULT 0,
  stock_estimate numeric(14,2) NOT NULL DEFAULT 0,
  created_count int NOT NULL DEFAULT 0,
  started_count int NOT NULL DEFAULT 0,
  completed_count int NOT NULL DEFAULT 0,
  canceled_count int NOT NULL DEFAULT 0,
  reopened_count int NOT NULL DEFAULT 0,
  completed_estimate numeric(14,2) NOT NULL DEFAULT 0,
  lead_time_sum_s bigint NOT NULL DEFAULT 0,
  cycle_time_sum_s bigint NOT NULL DEFAULT 0,
  lead_time_hist int[] NOT NULL,
  cycle_time_hist int[] NOT NULL,
  computed_at timestamptz NOT NULL DEFAULT now(),
  PRIMARY KEY (workspace_id, stat_date, team_id, project_id, assignee_id, issue_type_id, priority, status_id, security_level_id),
  UNIQUE (workspace_id, id, stat_date),
  FOREIGN KEY (workspace_id) REFERENCES workspaces (id) ON DELETE CASCADE,
  CHECK (array_length(lead_time_hist, 1) = 16 AND array_length(cycle_time_hist, 1) = 16)
) PARTITION BY RANGE (stat_date);

CREATE INDEX ix_daily_issue_stats_team ON daily_issue_stats (workspace_id, team_id, stat_date);

CREATE INDEX ix_daily_issue_stats_project ON daily_issue_stats (workspace_id, project_id, stat_date) WHERE project_id <> '00000000-0000-0000-0000-000000000000'::uuid;

CREATE INDEX ix_daily_issue_stats_assignee ON daily_issue_stats (workspace_id, assignee_id, stat_date) WHERE assignee_id <> '00000000-0000-0000-0000-000000000000'::uuid;

CREATE TABLE daily_issue_stats_default PARTITION OF daily_issue_stats DEFAULT;
INSERT INTO partition_registry (partition_name, parent_table, class, range_from, range_to) VALUES ('daily_issue_stats_default', 'daily_issue_stats', 'L', '-infinity', 'infinity');
INSERT INTO partition_gate (parent_table, default_rows) VALUES ('daily_issue_stats', 0);
SET LOCAL ROLE draqen_definer;
GRANT EXECUTE ON FUNCTION ops.partition_default_guard() TO SESSION_USER;
RESET ROLE;
CREATE TRIGGER partition_default_count AFTER INSERT OR DELETE ON daily_issue_stats_default FOR EACH ROW EXECUTE FUNCTION ops.partition_default_guard('daily_issue_stats');
CREATE TRIGGER partition_default_truncate AFTER TRUNCATE ON daily_issue_stats_default FOR EACH STATEMENT EXECUTE FUNCTION ops.partition_default_guard('daily_issue_stats');
SET LOCAL ROLE draqen_definer;
REVOKE EXECUTE ON FUNCTION ops.partition_default_guard() FROM SESSION_USER;
RESET ROLE;
ALTER TABLE daily_issue_stats_default ENABLE ROW LEVEL SECURITY;
ALTER TABLE daily_issue_stats_default FORCE ROW LEVEL SECURITY;

CREATE TABLE daily_issue_stats_team (
  id uuid NOT NULL DEFAULT gen_random_uuid(),
  workspace_id uuid NOT NULL,
  stat_date date NOT NULL,
  team_id uuid NOT NULL,
  issue_type_id uuid NOT NULL,
  priority smallint NOT NULL CHECK (priority BETWEEN 0 AND 4),
  status_category text NOT NULL CHECK (status_category IN ('triage', 'backlog', 'unstarted', 'started', 'completed', 'canceled')),
  security_level_id uuid NOT NULL DEFAULT '00000000-0000-0000-0000-000000000000',
  stock_count int NOT NULL DEFAULT 0,
  stock_estimate numeric(14,2) NOT NULL DEFAULT 0,
  created_count int NOT NULL DEFAULT 0,
  started_count int NOT NULL DEFAULT 0,
  completed_count int NOT NULL DEFAULT 0,
  canceled_count int NOT NULL DEFAULT 0,
  reopened_count int NOT NULL DEFAULT 0,
  completed_estimate numeric(14,2) NOT NULL DEFAULT 0,
  lead_time_sum_s bigint NOT NULL DEFAULT 0,
  cycle_time_sum_s bigint NOT NULL DEFAULT 0,
  lead_time_hist int[] NOT NULL,
  cycle_time_hist int[] NOT NULL,
  computed_at timestamptz NOT NULL DEFAULT now(),
  PRIMARY KEY (workspace_id, stat_date, team_id, issue_type_id, priority, status_category, security_level_id),
  UNIQUE (workspace_id, id),
  FOREIGN KEY (workspace_id) REFERENCES workspaces (id) ON DELETE CASCADE
);

CREATE TABLE daily_issue_stats_by_label (
  id uuid NOT NULL DEFAULT gen_random_uuid(),
  workspace_id uuid NOT NULL,
  stat_date date NOT NULL,
  team_id uuid NOT NULL,
  label_id uuid NOT NULL,
  status_category text NOT NULL CHECK (status_category IN ('triage', 'backlog', 'unstarted', 'started', 'completed', 'canceled')),
  priority smallint NOT NULL CHECK (priority BETWEEN 0 AND 4),
  security_level_id uuid NOT NULL DEFAULT '00000000-0000-0000-0000-000000000000',
  stock_count int NOT NULL DEFAULT 0,
  created_count int NOT NULL DEFAULT 0,
  completed_count int NOT NULL DEFAULT 0,
  canceled_count int NOT NULL DEFAULT 0,
  computed_at timestamptz NOT NULL DEFAULT now(),
  PRIMARY KEY (workspace_id, stat_date, team_id, label_id, status_category, priority, security_level_id),
  UNIQUE (workspace_id, id),
  FOREIGN KEY (workspace_id) REFERENCES workspaces (id) ON DELETE CASCADE
);

CREATE INDEX ix_daily_issue_stats_by_label_label ON daily_issue_stats_by_label (workspace_id, label_id, stat_date);

CREATE TABLE daily_issue_stats_by_customer (
  id uuid NOT NULL DEFAULT gen_random_uuid(),
  workspace_id uuid NOT NULL,
  stat_date date NOT NULL,
  customer_id uuid NOT NULL,
  team_id uuid NOT NULL,
  status_category text NOT NULL CHECK (status_category IN ('triage', 'backlog', 'unstarted', 'started', 'completed', 'canceled')),
  priority smallint NOT NULL CHECK (priority BETWEEN 0 AND 4),
  security_level_id uuid NOT NULL DEFAULT '00000000-0000-0000-0000-000000000000',
  stock_count int NOT NULL DEFAULT 0,
  created_count int NOT NULL DEFAULT 0,
  completed_count int NOT NULL DEFAULT 0,
  canceled_count int NOT NULL DEFAULT 0,
  reopened_count int NOT NULL DEFAULT 0,
  lead_time_sum_s bigint NOT NULL DEFAULT 0,
  lead_time_hist int[] NOT NULL,
  computed_at timestamptz NOT NULL DEFAULT now(),
  PRIMARY KEY (workspace_id, stat_date, customer_id, team_id, status_category, priority, security_level_id),
  UNIQUE (workspace_id, id),
  FOREIGN KEY (workspace_id) REFERENCES workspaces (id) ON DELETE CASCADE
);

CREATE INDEX ix_daily_issue_stats_by_customer_customer ON daily_issue_stats_by_customer (workspace_id, customer_id, stat_date);

CREATE TABLE sla_stats_daily (
  id uuid NOT NULL DEFAULT gen_random_uuid(),
  workspace_id uuid NOT NULL,
  stat_date date NOT NULL,
  metric text NOT NULL CHECK (metric IN ('first_response', 'resolution', 'triage')),
  team_id uuid NOT NULL,
  policy_id uuid NOT NULL,
  priority smallint NOT NULL CHECK (priority BETWEEN 0 AND 4),
  customer_id uuid NOT NULL DEFAULT '00000000-0000-0000-0000-000000000000',
  security_level_id uuid NOT NULL DEFAULT '00000000-0000-0000-0000-000000000000',
  assignee_id uuid NOT NULL DEFAULT '00000000-0000-0000-0000-000000000000',
  started_count int NOT NULL DEFAULT 0 CHECK (started_count >= 0),
  met_count int NOT NULL DEFAULT 0 CHECK (met_count >= 0),
  met_late_count int NOT NULL DEFAULT 0 CHECK (met_late_count >= 0),
  breached_count int NOT NULL DEFAULT 0 CHECK (breached_count >= 0),
  at_risk_count int NOT NULL DEFAULT 0 CHECK (at_risk_count >= 0),
  stopped_count int NOT NULL DEFAULT 0 CHECK (stopped_count >= 0),
  elapsed_sum_s bigint NOT NULL DEFAULT 0,
  target_sum_s bigint NOT NULL DEFAULT 0,
  paused_sum_s bigint NOT NULL DEFAULT 0,
  elapsed_hist int[] NOT NULL,
  computed_at timestamptz NOT NULL DEFAULT now(),
  PRIMARY KEY (workspace_id, stat_date, metric, team_id, policy_id, priority, customer_id, assignee_id, security_level_id),
  UNIQUE (workspace_id, id, stat_date),
  FOREIGN KEY (workspace_id) REFERENCES workspaces (id) ON DELETE CASCADE,
  CHECK (met_late_count <= met_count),
  CHECK (array_length(elapsed_hist, 1) = 32)
) PARTITION BY RANGE (stat_date);

CREATE INDEX ix_sla_stats_daily_team ON sla_stats_daily (workspace_id, team_id, stat_date);

CREATE INDEX ix_sla_stats_daily_policy ON sla_stats_daily (workspace_id, policy_id, stat_date);

CREATE INDEX ix_sla_stats_daily_customer ON sla_stats_daily (workspace_id, customer_id, stat_date) WHERE customer_id <> '00000000-0000-0000-0000-000000000000'::uuid;

CREATE INDEX ix_sla_stats_daily_assignee ON sla_stats_daily (workspace_id, assignee_id, stat_date) WHERE assignee_id <> '00000000-0000-0000-0000-000000000000'::uuid;

CREATE TABLE sla_stats_daily_default PARTITION OF sla_stats_daily DEFAULT;
INSERT INTO partition_registry (partition_name, parent_table, class, range_from, range_to) VALUES ('sla_stats_daily_default', 'sla_stats_daily', 'L', '-infinity', 'infinity');
INSERT INTO partition_gate (parent_table, default_rows) VALUES ('sla_stats_daily', 0);
SET LOCAL ROLE draqen_definer;
GRANT EXECUTE ON FUNCTION ops.partition_default_guard() TO SESSION_USER;
RESET ROLE;
CREATE TRIGGER partition_default_count AFTER INSERT OR DELETE ON sla_stats_daily_default FOR EACH ROW EXECUTE FUNCTION ops.partition_default_guard('sla_stats_daily');
CREATE TRIGGER partition_default_truncate AFTER TRUNCATE ON sla_stats_daily_default FOR EACH STATEMENT EXECUTE FUNCTION ops.partition_default_guard('sla_stats_daily');
SET LOCAL ROLE draqen_definer;
REVOKE EXECUTE ON FUNCTION ops.partition_default_guard() FROM SESSION_USER;
RESET ROLE;
ALTER TABLE sla_stats_daily_default ENABLE ROW LEVEL SECURITY;
ALTER TABLE sla_stats_daily_default FORCE ROW LEVEL SECURITY;

CREATE TABLE daily_time_stats (
  id uuid NOT NULL DEFAULT gen_random_uuid(),
  workspace_id uuid NOT NULL,
  stat_date date NOT NULL,
  user_id uuid NOT NULL,
  team_id uuid NOT NULL,
  project_id uuid NOT NULL,
  issue_type_id uuid NOT NULL,
  customer_id uuid NOT NULL,
  is_billable boolean NOT NULL,
  security_level_id uuid NOT NULL DEFAULT '00000000-0000-0000-0000-000000000000',
  logged_s bigint NOT NULL,
  entry_count int NOT NULL,
  estimate_s bigint,
  computed_at timestamptz NOT NULL DEFAULT now(),
  PRIMARY KEY (workspace_id, stat_date, user_id, team_id, project_id, issue_type_id, customer_id, is_billable, security_level_id),
  UNIQUE (workspace_id, id, stat_date),
  FOREIGN KEY (workspace_id) REFERENCES workspaces (id) ON DELETE CASCADE
) PARTITION BY RANGE (stat_date);

CREATE INDEX ix_daily_time_stats_team ON daily_time_stats (workspace_id, team_id, stat_date);

CREATE INDEX ix_daily_time_stats_user ON daily_time_stats (workspace_id, user_id, stat_date);

CREATE TABLE daily_time_stats_default PARTITION OF daily_time_stats DEFAULT;
INSERT INTO partition_registry (partition_name, parent_table, class, range_from, range_to) VALUES ('daily_time_stats_default', 'daily_time_stats', 'L', '-infinity', 'infinity');
INSERT INTO partition_gate (parent_table, default_rows) VALUES ('daily_time_stats', 0);
SET LOCAL ROLE draqen_definer;
GRANT EXECUTE ON FUNCTION ops.partition_default_guard() TO SESSION_USER;
RESET ROLE;
CREATE TRIGGER partition_default_count AFTER INSERT OR DELETE ON daily_time_stats_default FOR EACH ROW EXECUTE FUNCTION ops.partition_default_guard('daily_time_stats');
CREATE TRIGGER partition_default_truncate AFTER TRUNCATE ON daily_time_stats_default FOR EACH STATEMENT EXECUTE FUNCTION ops.partition_default_guard('daily_time_stats');
SET LOCAL ROLE draqen_definer;
REVOKE EXECUTE ON FUNCTION ops.partition_default_guard() FROM SESSION_USER;
RESET ROLE;
ALTER TABLE daily_time_stats_default ENABLE ROW LEVEL SECURITY;
ALTER TABLE daily_time_stats_default FORCE ROW LEVEL SECURITY;

CREATE TABLE daily_issue_level_counts (
  id uuid NOT NULL DEFAULT gen_random_uuid(),
  workspace_id uuid NOT NULL,
  stat_date date NOT NULL,
  security_level_id uuid NOT NULL CHECK (security_level_id <> '00000000-0000-0000-0000-000000000000'::uuid),
  team_id uuid NOT NULL,
  issue_type_id uuid NOT NULL,
  priority smallint NOT NULL CHECK (priority BETWEEN 0 AND 4),
  status_category text NOT NULL CHECK (status_category IN ('triage', 'backlog', 'unstarted', 'started', 'completed', 'canceled')),
  stock_count int NOT NULL DEFAULT 0,
  stock_estimate numeric(14,2) NOT NULL DEFAULT 0,
  created_count int NOT NULL DEFAULT 0,
  completed_count int NOT NULL DEFAULT 0,
  canceled_count int NOT NULL DEFAULT 0,
  reopened_count int NOT NULL DEFAULT 0,
  PRIMARY KEY (workspace_id, stat_date, security_level_id, team_id, issue_type_id, priority, status_category),
  UNIQUE (workspace_id, id, stat_date),
  FOREIGN KEY (workspace_id) REFERENCES workspaces (id) ON DELETE CASCADE
) PARTITION BY RANGE (stat_date);

CREATE TABLE daily_issue_level_counts_default PARTITION OF daily_issue_level_counts DEFAULT;
INSERT INTO partition_registry (partition_name, parent_table, class, range_from, range_to) VALUES ('daily_issue_level_counts_default', 'daily_issue_level_counts', 'L', '-infinity', 'infinity');
INSERT INTO partition_gate (parent_table, default_rows) VALUES ('daily_issue_level_counts', 0);
SET LOCAL ROLE draqen_definer;
GRANT EXECUTE ON FUNCTION ops.partition_default_guard() TO SESSION_USER;
RESET ROLE;
CREATE TRIGGER partition_default_count AFTER INSERT OR DELETE ON daily_issue_level_counts_default FOR EACH ROW EXECUTE FUNCTION ops.partition_default_guard('daily_issue_level_counts');
CREATE TRIGGER partition_default_truncate AFTER TRUNCATE ON daily_issue_level_counts_default FOR EACH STATEMENT EXECUTE FUNCTION ops.partition_default_guard('daily_issue_level_counts');
SET LOCAL ROLE draqen_definer;
REVOKE EXECUTE ON FUNCTION ops.partition_default_guard() FROM SESSION_USER;
RESET ROLE;
ALTER TABLE daily_issue_level_counts_default ENABLE ROW LEVEL SECURITY;
ALTER TABLE daily_issue_level_counts_default FORCE ROW LEVEL SECURITY;

CREATE TABLE analytics_watermarks (
  id uuid NOT NULL DEFAULT gen_random_uuid(),
  workspace_id uuid NOT NULL,
  rollup text NOT NULL,
  last_sync_id bigint NOT NULL DEFAULT 0,
  last_event_at timestamptz,
  dirty jsonb NOT NULL DEFAULT '[]',
  last_run_at timestamptz,
  last_ok_at timestamptz,
  status text NOT NULL DEFAULT 'idle' CHECK (status IN ('idle', 'running', 'error')),
  error text,
  PRIMARY KEY (workspace_id, rollup),
  UNIQUE (workspace_id, id),
  FOREIGN KEY (workspace_id) REFERENCES workspaces (id) ON DELETE CASCADE
);

CREATE INDEX ix_analytics_watermarks_ops ON analytics_watermarks (status, last_run_at) WHERE status <> 'idle';

CREATE TABLE analytics_cache (
  id uuid NOT NULL DEFAULT gen_random_uuid(),
  workspace_id uuid NOT NULL,
  key_hash bytea NOT NULL,
  visibility_hash bytea NOT NULL,
  result jsonb NOT NULL,
  as_of timestamptz NOT NULL,
  computed_at timestamptz NOT NULL DEFAULT now(),
  expires_at timestamptz NOT NULL,
  hit_count int NOT NULL DEFAULT 0,
  PRIMARY KEY (workspace_id, key_hash),
  UNIQUE (workspace_id, id),
  FOREIGN KEY (workspace_id) REFERENCES workspaces (id) ON DELETE CASCADE
);
CREATE INDEX ix_analytics_cache_expires ON analytics_cache (expires_at);
ALTER TABLE analytics_cache SET UNLOGGED;

CREATE VIEW analytics_health WITH (security_invoker = true) AS
  SELECT workspace_id, rollup, status, last_event_at, last_run_at, last_ok_at, error, (extract(epoch FROM now() - last_ok_at))::bigint AS lag_s FROM analytics_watermarks;

ALTER TABLE daily_issue_stats ENABLE ROW LEVEL SECURITY;
ALTER TABLE daily_issue_stats FORCE ROW LEVEL SECURITY;
CREATE POLICY ws_isolation ON daily_issue_stats USING (workspace_id = nullif(current_setting('app.workspace_id', true), '')::uuid) WITH CHECK (workspace_id = nullif(current_setting('app.workspace_id', true), '')::uuid);

ALTER TABLE daily_issue_stats_team ENABLE ROW LEVEL SECURITY;
ALTER TABLE daily_issue_stats_team FORCE ROW LEVEL SECURITY;
CREATE POLICY ws_isolation ON daily_issue_stats_team USING (workspace_id = nullif(current_setting('app.workspace_id', true), '')::uuid) WITH CHECK (workspace_id = nullif(current_setting('app.workspace_id', true), '')::uuid);

ALTER TABLE daily_issue_stats_by_label ENABLE ROW LEVEL SECURITY;
ALTER TABLE daily_issue_stats_by_label FORCE ROW LEVEL SECURITY;
CREATE POLICY ws_isolation ON daily_issue_stats_by_label USING (workspace_id = nullif(current_setting('app.workspace_id', true), '')::uuid) WITH CHECK (workspace_id = nullif(current_setting('app.workspace_id', true), '')::uuid);

ALTER TABLE daily_issue_stats_by_customer ENABLE ROW LEVEL SECURITY;
ALTER TABLE daily_issue_stats_by_customer FORCE ROW LEVEL SECURITY;
CREATE POLICY ws_isolation ON daily_issue_stats_by_customer USING (workspace_id = nullif(current_setting('app.workspace_id', true), '')::uuid) WITH CHECK (workspace_id = nullif(current_setting('app.workspace_id', true), '')::uuid);

ALTER TABLE sla_stats_daily ENABLE ROW LEVEL SECURITY;
ALTER TABLE sla_stats_daily FORCE ROW LEVEL SECURITY;
CREATE POLICY ws_isolation ON sla_stats_daily USING (workspace_id = nullif(current_setting('app.workspace_id', true), '')::uuid) WITH CHECK (workspace_id = nullif(current_setting('app.workspace_id', true), '')::uuid);

ALTER TABLE daily_time_stats ENABLE ROW LEVEL SECURITY;
ALTER TABLE daily_time_stats FORCE ROW LEVEL SECURITY;
CREATE POLICY ws_isolation ON daily_time_stats USING (workspace_id = nullif(current_setting('app.workspace_id', true), '')::uuid) WITH CHECK (workspace_id = nullif(current_setting('app.workspace_id', true), '')::uuid);

ALTER TABLE daily_issue_level_counts ENABLE ROW LEVEL SECURITY;
ALTER TABLE daily_issue_level_counts FORCE ROW LEVEL SECURITY;
CREATE POLICY ws_isolation ON daily_issue_level_counts USING (workspace_id = nullif(current_setting('app.workspace_id', true), '')::uuid) WITH CHECK (workspace_id = nullif(current_setting('app.workspace_id', true), '')::uuid);

ALTER TABLE analytics_watermarks ENABLE ROW LEVEL SECURITY;
ALTER TABLE analytics_watermarks FORCE ROW LEVEL SECURITY;
CREATE POLICY ws_isolation ON analytics_watermarks USING (workspace_id = nullif(current_setting('app.workspace_id', true), '')::uuid) WITH CHECK (workspace_id = nullif(current_setting('app.workspace_id', true), '')::uuid);

ALTER TABLE analytics_cache ENABLE ROW LEVEL SECURITY;
ALTER TABLE analytics_cache FORCE ROW LEVEL SECURITY;
CREATE POLICY ws_isolation ON analytics_cache USING (workspace_id = nullif(current_setting('app.workspace_id', true), '')::uuid) WITH CHECK (workspace_id = nullif(current_setting('app.workspace_id', true), '')::uuid);

REVOKE ALL ON daily_issue_stats, daily_issue_stats_team, daily_issue_stats_by_label, daily_issue_stats_by_customer, sla_stats_daily, daily_time_stats, daily_issue_level_counts, analytics_watermarks, daily_issue_stats_default, sla_stats_daily_default, daily_time_stats_default, daily_issue_level_counts_default, analytics_cache, analytics_health FROM PUBLIC;

GRANT SELECT ON daily_issue_stats, daily_issue_stats_team, daily_issue_stats_by_label, daily_issue_stats_by_customer, sla_stats_daily, daily_time_stats, daily_issue_level_counts, analytics_watermarks, daily_issue_stats_default, sla_stats_daily_default, daily_time_stats_default, daily_issue_level_counts_default TO draqen_app;

GRANT SELECT, INSERT, UPDATE, DELETE ON daily_issue_stats, daily_issue_stats_team, daily_issue_stats_by_label, daily_issue_stats_by_customer, sla_stats_daily, daily_time_stats, daily_issue_level_counts, analytics_watermarks, daily_issue_stats_default, sla_stats_daily_default, daily_time_stats_default, daily_issue_level_counts_default TO draqen_rollup;

REVOKE INSERT, UPDATE, DELETE ON daily_issue_stats, daily_issue_stats_team, daily_issue_stats_by_label, daily_issue_stats_by_customer, sla_stats_daily, daily_time_stats, daily_issue_level_counts, analytics_watermarks, daily_issue_stats_default, sla_stats_daily_default, daily_time_stats_default, daily_issue_level_counts_default FROM draqen_app;

GRANT SELECT, INSERT, UPDATE, DELETE ON analytics_cache TO draqen_app;

GRANT SELECT, INSERT, UPDATE, DELETE ON analytics_cache TO draqen_rollup;

GRANT SELECT ON analytics_health TO draqen_app;
