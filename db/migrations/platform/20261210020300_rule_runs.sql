-- +module: platform
-- +phase: expand
-- Owner: F00 (U108, third file). rule_runs and rule_run_actions of data-model 06 sections 3.5 and 3.6, both PART-M (monthly on created_at, class M, 90 days by
-- partition drop; the 30 day dry-run purge is a batch delete). Additive: nothing existing is altered.
-- Tenant rule for partitioned tables (migrationlint tenant-unique): PK (id, created_at) and UNIQUE (workspace_id, id, created_at); ENABLE and FORCE RLS with the DEC-1
-- ws_isolation policy on the parent and on every partition (DEFAULT and the three bootstrap months), all registered in partition_registry. The documented
-- partitioned-table exception (data-model 06 section 0): rule_runs keeps logical references to rules and config_versions (no FK). docs ddl 06 has no FK line for
-- rule_run_actions either, so none is created; the model's composite FK (workspace_id, run_id, created_at) -> rule_runs ON DELETE CASCADE is an OPEN item of the PR.
-- The seven indexes of 3.5 and the two of 3.6 are created on the parents (local per partition). Ids have no default (callers supply UUIDv7).
-- Grants (draqen_app only; nothing for PUBLIC or any other role): runs are read, created, finished (status, trace, error and timing columns) and deleted (dry-run
-- purge); actions are read, created and deleted. OPEN (PR): the default-guard triggers on the new DEFAULT partitions. The partition_gate rows are inserted below (empty at creation).
-- +goose Up

CREATE TABLE rule_runs (
  id uuid NOT NULL,
  created_at timestamptz NOT NULL DEFAULT now(),
  workspace_id uuid NOT NULL,
  rule_id uuid NOT NULL,
  rule_version_no int NOT NULL,
  config_version_id uuid,
  trigger_type text NOT NULL,
  trigger_event_id uuid,
  subject_type text,
  subject_id uuid,
  chain_id uuid NOT NULL,
  chain_depth smallint NOT NULL DEFAULT 0 CHECK (chain_depth >= 0),
  parent_run_id uuid,
  actor_type text NOT NULL CHECK (actor_type IN ('user', 'api_key', 'app', 'rule', 'loop', 'integration', 'sync', 'import', 'system', 'share_link')),
  actor_id uuid,
  caused_by_actor_type text CHECK (caused_by_actor_type IN ('user', 'api_key', 'app', 'rule', 'loop', 'integration', 'sync', 'import', 'system', 'share_link')),
  caused_by_actor_id uuid,
  run_as_type text NOT NULL,
  status text NOT NULL CHECK (status IN ('running', 'applied', 'partial', 'error', 'blocked_loop', 'blocked_limit', 'waiting', 'canceled', 'dry_run', 'skipped_no_match')),
  skip_reason text CHECK (skip_reason IN ('depth', 'reentry', 'origin', 'disabled', 'limit_throttled', 'cascade_cycle')),
  is_dry_run boolean NOT NULL DEFAULT false,
  counted_toward_quota boolean NOT NULL DEFAULT false,
  conditions_trace jsonb,
  duration_ms int CHECK (duration_ms >= 0),
  error_code text,
  error_message text CHECK (char_length(error_message) <= 2048),
  finished_at timestamptz,
  PRIMARY KEY (id, created_at),
  UNIQUE (workspace_id, id, created_at)
) PARTITION BY RANGE (created_at);
CREATE INDEX ix_rule_runs_rule ON rule_runs (workspace_id, rule_id, created_at DESC, id DESC);
CREATE INDEX ix_rule_runs_list ON rule_runs (workspace_id, created_at DESC, id DESC);
CREATE INDEX ix_rule_runs_failures ON rule_runs (workspace_id, status, created_at DESC) WHERE status IN ('error', 'partial', 'blocked_loop', 'blocked_limit');
CREATE INDEX ix_rule_runs_trigger_event ON rule_runs (workspace_id, trigger_event_id);
CREATE INDEX ix_rule_runs_chain ON rule_runs (chain_id);
CREATE INDEX ix_rule_runs_subject ON rule_runs (workspace_id, subject_type, subject_id, created_at DESC);
CREATE INDEX ix_rule_runs_rule_failures ON rule_runs (workspace_id, rule_id, created_at DESC, id DESC) WHERE status IN ('error', 'partial', 'blocked_loop', 'blocked_limit');

CREATE TABLE rule_run_actions (
  id uuid NOT NULL,
  created_at timestamptz NOT NULL DEFAULT now(),
  workspace_id uuid NOT NULL,
  run_id uuid NOT NULL,
  seq smallint NOT NULL CHECK (seq >= 0),
  step_id text NOT NULL,
  action_type text NOT NULL,
  target_type text,
  target_id uuid,
  status text NOT NULL CHECK (status IN ('applied', 'skipped', 'error', 'simulated')),
  before jsonb,
  after jsonb,
  result jsonb,
  error_code text,
  error_message text,
  duration_ms int CHECK (duration_ms >= 0),
  PRIMARY KEY (id, created_at),
  UNIQUE (workspace_id, id, created_at),
  UNIQUE (run_id, seq, created_at)
) PARTITION BY RANGE (created_at);
CREATE INDEX ix_rule_run_actions_run ON rule_run_actions (workspace_id, run_id, seq);
CREATE INDEX ix_rule_run_actions_target ON rule_run_actions (workspace_id, target_type, target_id, created_at DESC);

CREATE TABLE rule_runs_default PARTITION OF rule_runs DEFAULT;
CREATE TABLE rule_runs_2026_12 PARTITION OF rule_runs FOR VALUES FROM ('2026-12-01 00:00:00+00') TO ('2027-01-01 00:00:00+00');
CREATE TABLE rule_runs_2027_01 PARTITION OF rule_runs FOR VALUES FROM ('2027-01-01 00:00:00+00') TO ('2027-02-01 00:00:00+00');
CREATE TABLE rule_runs_2027_02 PARTITION OF rule_runs FOR VALUES FROM ('2027-02-01 00:00:00+00') TO ('2027-03-01 00:00:00+00');
CREATE TABLE rule_run_actions_default PARTITION OF rule_run_actions DEFAULT;
CREATE TABLE rule_run_actions_2026_12 PARTITION OF rule_run_actions FOR VALUES FROM ('2026-12-01 00:00:00+00') TO ('2027-01-01 00:00:00+00');
CREATE TABLE rule_run_actions_2027_01 PARTITION OF rule_run_actions FOR VALUES FROM ('2027-01-01 00:00:00+00') TO ('2027-02-01 00:00:00+00');
CREATE TABLE rule_run_actions_2027_02 PARTITION OF rule_run_actions FOR VALUES FROM ('2027-02-01 00:00:00+00') TO ('2027-03-01 00:00:00+00');
INSERT INTO partition_registry (partition_name, parent_table, class, range_from, range_to) VALUES
  ('rule_runs_default', 'rule_runs', 'M', '-infinity', 'infinity'),
  ('rule_runs_2026_12', 'rule_runs', 'M', '2026-12-01 00:00:00+00', '2027-01-01 00:00:00+00'),
  ('rule_runs_2027_01', 'rule_runs', 'M', '2027-01-01 00:00:00+00', '2027-02-01 00:00:00+00'),
  ('rule_runs_2027_02', 'rule_runs', 'M', '2027-02-01 00:00:00+00', '2027-03-01 00:00:00+00'),
  ('rule_run_actions_default', 'rule_run_actions', 'M', '-infinity', 'infinity'),
  ('rule_run_actions_2026_12', 'rule_run_actions', 'M', '2026-12-01 00:00:00+00', '2027-01-01 00:00:00+00'),
  ('rule_run_actions_2027_01', 'rule_run_actions', 'M', '2027-01-01 00:00:00+00', '2027-02-01 00:00:00+00'),
  ('rule_run_actions_2027_02', 'rule_run_actions', 'M', '2027-02-01 00:00:00+00', '2027-03-01 00:00:00+00');

INSERT INTO partition_gate (parent_table, default_rows) VALUES ('rule_runs', 0), ('rule_run_actions', 0);

ALTER TABLE rule_runs ENABLE ROW LEVEL SECURITY;
ALTER TABLE rule_runs FORCE ROW LEVEL SECURITY;
CREATE POLICY ws_isolation ON rule_runs USING (workspace_id = nullif(current_setting('app.workspace_id', true), '')::uuid) WITH CHECK (workspace_id = nullif(current_setting('app.workspace_id', true), '')::uuid);
ALTER TABLE rule_runs_default ENABLE ROW LEVEL SECURITY;
ALTER TABLE rule_runs_default FORCE ROW LEVEL SECURITY;
ALTER TABLE rule_runs_2026_12 ENABLE ROW LEVEL SECURITY;
ALTER TABLE rule_runs_2026_12 FORCE ROW LEVEL SECURITY;
ALTER TABLE rule_runs_2027_01 ENABLE ROW LEVEL SECURITY;
ALTER TABLE rule_runs_2027_01 FORCE ROW LEVEL SECURITY;
ALTER TABLE rule_runs_2027_02 ENABLE ROW LEVEL SECURITY;
ALTER TABLE rule_runs_2027_02 FORCE ROW LEVEL SECURITY;
ALTER TABLE rule_run_actions ENABLE ROW LEVEL SECURITY;
ALTER TABLE rule_run_actions FORCE ROW LEVEL SECURITY;
CREATE POLICY ws_isolation ON rule_run_actions USING (workspace_id = nullif(current_setting('app.workspace_id', true), '')::uuid) WITH CHECK (workspace_id = nullif(current_setting('app.workspace_id', true), '')::uuid);
ALTER TABLE rule_run_actions_default ENABLE ROW LEVEL SECURITY;
ALTER TABLE rule_run_actions_default FORCE ROW LEVEL SECURITY;
ALTER TABLE rule_run_actions_2026_12 ENABLE ROW LEVEL SECURITY;
ALTER TABLE rule_run_actions_2026_12 FORCE ROW LEVEL SECURITY;
ALTER TABLE rule_run_actions_2027_01 ENABLE ROW LEVEL SECURITY;
ALTER TABLE rule_run_actions_2027_01 FORCE ROW LEVEL SECURITY;
ALTER TABLE rule_run_actions_2027_02 ENABLE ROW LEVEL SECURITY;
ALTER TABLE rule_run_actions_2027_02 FORCE ROW LEVEL SECURITY;

REVOKE ALL ON rule_runs, rule_run_actions FROM PUBLIC;
REVOKE ALL ON rule_runs_default, rule_runs_2026_12, rule_runs_2027_01, rule_runs_2027_02, rule_run_actions_default, rule_run_actions_2026_12, rule_run_actions_2027_01, rule_run_actions_2027_02 FROM PUBLIC;

GRANT SELECT, INSERT, DELETE ON rule_runs, rule_run_actions TO draqen_app;
GRANT UPDATE (status, skip_reason, conditions_trace, duration_ms, error_code, error_message, finished_at, counted_toward_quota) ON rule_runs TO draqen_app;
GRANT SELECT, INSERT, DELETE ON rule_runs_default, rule_runs_2026_12, rule_runs_2027_01, rule_runs_2027_02 TO draqen_app;
GRANT UPDATE (status, skip_reason, conditions_trace, duration_ms, error_code, error_message, finished_at, counted_toward_quota) ON rule_runs_default, rule_runs_2026_12, rule_runs_2027_01, rule_runs_2027_02 TO draqen_app;
GRANT SELECT, INSERT, DELETE ON rule_run_actions_default, rule_run_actions_2026_12, rule_run_actions_2027_01, rule_run_actions_2027_02 TO draqen_app;
