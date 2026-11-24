-- +module: platform
-- +phase: expand
-- Owner: F00 (U81). Runtime tables of data-model 06: queue (9.1, 9.8, 9.9), idempotency (9.4), entitlements and plans (13.1 to 13.5),
-- usage and rate limits (13.7 to 13.10), feature flags and instance config (17.1, 17.2). partition_registry belongs to U80; none of these
-- tables is partitioned in data-model 06, so no partition and no partition_registry row is created here.
-- Grants to draqen_app and draqen_system, the system-role policies (jobs claim, feature_flags NULL-workspace rows, rate_limit_buckets,
-- daily_job_runs nil rows) and the public view of instance_config belong to the roles migration (DEC-1): those roles do not exist yet.
-- Tenant tables carry RLS (ENABLE and FORCE) with the DEC-1 policy and UNIQUE (workspace_id, id). Where data-model 06 keys a tenant table by a
-- natural primary key (idempotency_keys, usage_counters, rate_limit_buckets, api_usage_hourly, daily_job_runs, workspace_plans), a surrogate
-- id column is added only so that UNIQUE (workspace_id, id) exists, as migrationlint requires for every table with workspace_id.
-- Instance tables (job_kinds, plans, feature_registry, plan_entitlements, instance_config) have no workspace_id and no RLS (INST-RO): no
-- tenant grant is made here, so a tenant role can read them only after the roles migration grants SELECT.
-- +goose Up

CREATE TABLE job_kinds (
  key text PRIMARY KEY,
  queue text NOT NULL,
  owner_domain text NOT NULL CHECK (owner_domain IN ('01', '02', '03', '04', '05', '06')),
  cadence text CHECK (cadence IN ('1m', '5m', '10m', '15m', 'hourly', 'daily', 'nightly', 'weekly', 'monthly')),
  schedule_slot text,
  schedule_class text CHECK (schedule_class IN ('T', 'I', 'W')),
  run_mode text NOT NULL DEFAULT 'queued' CHECK (run_mode IN ('queued', 'inline')),
  max_attempts smallint NOT NULL DEFAULT 5 CHECK (max_attempts BETWEEN 1 AND 5),
  timeout_s int NOT NULL CHECK (timeout_s > 0),
  supports_dry_run boolean NOT NULL DEFAULT false,
  retention_key text,
  enabled boolean NOT NULL DEFAULT true,
  event_kind text,
  description text NOT NULL
);

CREATE TABLE jobs (
  id uuid PRIMARY KEY,
  workspace_id uuid,
  queue text NOT NULL CHECK (queue IN ('events-webhooks', 'events-notifications', 'notify-email', 'notify-slack', 'notify-teams', 'notify-push',
    'events-rules', 'events-sla', 'events-analytics', 'events-sync', 'events-index', 'events-rollups', 'events-views', 'events-publish',
    'events-config', 'events-audit-siem', 'jobs-import', 'jobs-export', 'jobs-reports', 'jobs-bulk', 'jobs-translate', 'jobs-index',
    'jobs-maintenance')),
  kind text NOT NULL REFERENCES job_kinds (key),
  payload jsonb NOT NULL DEFAULT '{}' CHECK (octet_length(payload::text) <= 65536),
  group_key text,
  priority smallint NOT NULL DEFAULT 5 CHECK (priority BETWEEN 1 AND 9),
  state text NOT NULL DEFAULT 'queued' CHECK (state IN ('queued', 'running', 'succeeded', 'failed', 'dead', 'canceled')),
  run_at timestamptz NOT NULL DEFAULT now(),
  attempts smallint NOT NULL DEFAULT 0 CHECK (attempts >= 0),
  max_attempts smallint NOT NULL DEFAULT 5 CHECK (max_attempts BETWEEN 1 AND 5),
  backoff_s int NOT NULL DEFAULT 30 CHECK (backoff_s BETWEEN 1 AND 3600),
  locked_by text,
  locked_until timestamptz,
  heartbeat_at timestamptz,
  idempotency_key text,
  chain_id uuid,
  chain_depth smallint CHECK (chain_depth >= 0),
  request_id text,
  requested_by_id uuid,
  result jsonb,
  last_error text,
  created_at timestamptz NOT NULL DEFAULT now(),
  started_at timestamptz,
  finished_at timestamptz,
  dispatched_at timestamptz,
  UNIQUE (workspace_id, id)
);
CREATE INDEX ix_jobs_claim ON jobs (queue, priority, run_at, id) WHERE state = 'queued';
CREATE INDEX ix_jobs_reaper ON jobs (locked_until) WHERE state = 'running';
CREATE INDEX ix_jobs_history ON jobs (workspace_id, kind, created_at DESC);
CREATE INDEX ix_jobs_republish ON jobs (created_at) WHERE state = 'queued' AND dispatched_at IS NULL;
CREATE INDEX ix_jobs_kind ON jobs (kind);
CREATE UNIQUE INDEX uq_jobs_idempotency ON jobs (queue, coalesce(workspace_id, '00000000-0000-0000-0000-000000000000'::uuid), idempotency_key)
  WHERE idempotency_key IS NOT NULL AND state IN ('queued', 'running');

CREATE TABLE daily_job_runs (
  id uuid NOT NULL DEFAULT gen_random_uuid(),
  workspace_id uuid NOT NULL DEFAULT '00000000-0000-0000-0000-000000000000',
  job text NOT NULL,
  day date NOT NULL,
  ran_at timestamptz NOT NULL DEFAULT now(),
  PRIMARY KEY (job, day, workspace_id),
  UNIQUE (workspace_id, id)
);

CREATE TABLE idempotency_keys (
  id uuid NOT NULL DEFAULT gen_random_uuid(),
  workspace_id uuid NOT NULL,
  credential_ref text NOT NULL,
  scope text NOT NULL,
  key text NOT NULL CHECK (char_length(key) BETWEEN 1 AND 255),
  request_hash bytea NOT NULL,
  actor_id uuid,
  state text NOT NULL DEFAULT 'in_progress' CHECK (state IN ('in_progress', 'completed')),
  claimed_until timestamptz,
  generation bigint NOT NULL DEFAULT 1,
  response_status smallint,
  resource_ref uuid,
  last_sync_id bigint,
  change_group_id uuid,
  applied boolean NOT NULL DEFAULT false,
  etag text,
  chunk_results jsonb,
  response_body jsonb,
  response_headers jsonb,
  response_withheld boolean NOT NULL DEFAULT false,
  created_at timestamptz NOT NULL DEFAULT now(),
  expires_at timestamptz NOT NULL DEFAULT now() + interval '24 hours',
  PRIMARY KEY (workspace_id, credential_ref, scope, key),
  UNIQUE (workspace_id, id)
);
CREATE INDEX ix_idempotency_keys_expires ON idempotency_keys (expires_at);

CREATE TABLE plans (
  key text PRIMARY KEY,
  name text NOT NULL,
  rank smallint NOT NULL,
  is_public boolean NOT NULL DEFAULT true,
  description_i18n jsonb NOT NULL DEFAULT '{}'
);

CREATE TABLE feature_registry (
  key text PRIMARY KEY,
  kind text NOT NULL CHECK (kind IN ('boolean', 'limit', 'enum', 'quota')),
  unit text CHECK (unit IN ('count', 'bytes', 'chars', 'tokens', 'days', 'rps')),
  category text NOT NULL,
  default_value jsonb NOT NULL,
  enforced_in text[] NOT NULL,
  licensable boolean NOT NULL DEFAULT false,
  aliases text[] NOT NULL DEFAULT '{}',
  owner_domain text NOT NULL CHECK (owner_domain IN ('01', '02', '03', '04', '05', '06')),
  lock_mode text NOT NULL DEFAULT 'write_block' CHECK (lock_mode IN ('write_block', 'pause', 'degrade', 'hide')),
  description text NOT NULL
);

CREATE TABLE plan_entitlements (
  plan_key text NOT NULL REFERENCES plans (key) ON DELETE CASCADE,
  feature_key text NOT NULL REFERENCES feature_registry (key) ON DELETE CASCADE,
  value jsonb NOT NULL,
  PRIMARY KEY (plan_key, feature_key)
);
CREATE INDEX ix_plan_entitlements_feature ON plan_entitlements (feature_key);

CREATE TABLE workspace_plans (
  id uuid NOT NULL DEFAULT gen_random_uuid(),
  workspace_id uuid PRIMARY KEY,
  plan_key text NOT NULL DEFAULT 'free' REFERENCES plans (key),
  source text NOT NULL DEFAULT 'manual' CHECK (source IN ('manual', 'billing', 'license', 'trial', 'internal')),
  status text NOT NULL DEFAULT 'active' CHECK (status IN ('active', 'trialing', 'past_due', 'grace', 'expired', 'canceled')),
  seats int CHECK (seats >= 0),
  seat_policy text NOT NULL DEFAULT 'all_active_humans' CHECK (seat_policy IN ('all_active_humans', 'internal_only', 'weighted')),
  seat_weights jsonb,
  billing_cycle text CHECK (billing_cycle IN ('month', 'year')),
  over_limit_since timestamptz,
  valid_from timestamptz NOT NULL DEFAULT now(),
  valid_until timestamptz,
  trial_ends_at timestamptz,
  cancel_effective_at timestamptz,
  grace_days int CHECK (grace_days >= 0),
  license_id uuid,
  billing_ref text,
  updated_by_id uuid,
  created_at timestamptz NOT NULL DEFAULT now(),
  updated_at timestamptz NOT NULL DEFAULT now(),
  UNIQUE (workspace_id, id)
);
CREATE INDEX ix_workspace_plans_plan ON workspace_plans (plan_key);

CREATE TABLE workspace_entitlement_overrides (
  id uuid PRIMARY KEY,
  workspace_id uuid NOT NULL,
  feature_key text NOT NULL REFERENCES feature_registry (key),
  value jsonb NOT NULL,
  reason text NOT NULL,
  audit_ack boolean NOT NULL DEFAULT false,
  expires_at timestamptz,
  created_by_id uuid NOT NULL,
  created_at timestamptz NOT NULL DEFAULT now(),
  updated_at timestamptz NOT NULL DEFAULT now(),
  UNIQUE (workspace_id, id),
  UNIQUE (workspace_id, feature_key)
);
CREATE INDEX ix_workspace_entitlement_overrides_feature ON workspace_entitlement_overrides (feature_key);

CREATE TABLE usage_counters (
  id uuid NOT NULL DEFAULT gen_random_uuid(),
  workspace_id uuid NOT NULL,
  metric text NOT NULL CHECK (metric IN ('rule_evaluations', 'translation_chars', 'ai_tokens_in', 'ai_tokens_out', 'storage_bytes', 'api_requests',
    'api_cost', 'webhook_deliveries', 'emails_sent', 'export_bytes', 'seats_active', 'issues_created', 'seats_billed', 'issues_active', 'teams_active')),
  period_start date NOT NULL,
  dimension text NOT NULL DEFAULT '',
  kind text NOT NULL DEFAULT 'counter' CHECK (kind IN ('counter', 'gauge')),
  value bigint NOT NULL DEFAULT 0,
  limit_snapshot bigint,
  warned_80_at timestamptz,
  limit_reached_at timestamptz,
  last_flushed_at timestamptz NOT NULL DEFAULT now(),
  PRIMARY KEY (workspace_id, metric, period_start, dimension),
  UNIQUE (workspace_id, id)
);
CREATE INDEX ix_usage_counters_period ON usage_counters (workspace_id, period_start);

CREATE TABLE rate_limit_buckets (
  id uuid NOT NULL DEFAULT gen_random_uuid(),
  subject_kind text NOT NULL CHECK (subject_kind IN ('user', 'app_user', 'oauth_app', 'workspace_aggregate', 'ip', 'ui', 'identifier')),
  subject_id text NOT NULL,
  dimension text NOT NULL,
  workspace_id uuid,
  level double precision NOT NULL CHECK (level >= 0),
  capacity double precision NOT NULL CHECK (capacity > 0),
  leak_per_s double precision NOT NULL CHECK (leak_per_s >= 0),
  updated_at timestamptz NOT NULL,
  PRIMARY KEY (subject_kind, subject_id, dimension),
  UNIQUE (workspace_id, id)
);
-- UNLOGGED (13.8: a crash resets every bucket); set after creation because migrationlint cannot read the columns of CREATE UNLOGGED TABLE
ALTER TABLE rate_limit_buckets SET UNLOGGED;
CREATE INDEX ix_rate_limit_buckets_updated ON rate_limit_buckets (updated_at);

CREATE TABLE rate_limit_overrides (
  id uuid PRIMARY KEY,
  workspace_id uuid NOT NULL,
  subject_kind text NOT NULL CHECK (subject_kind IN ('workspace', 'user', 'oauth_app', 'api_key', 'oauth_grant')),
  subject_id uuid,
  multiplier numeric(5, 2) CHECK (multiplier > 0),
  requests_per_hour int CHECK (requests_per_hour > 0),
  complexity_per_hour int CHECK (complexity_per_hour > 0),
  endpoint_limits jsonb NOT NULL DEFAULT '{}',
  reason text NOT NULL,
  expires_at timestamptz,
  created_at timestamptz NOT NULL DEFAULT now(),
  updated_at timestamptz NOT NULL DEFAULT now(),
  UNIQUE (workspace_id, id)
);
CREATE UNIQUE INDEX uq_rate_limit_overrides_subject ON rate_limit_overrides
  (workspace_id, subject_kind, coalesce(subject_id, '00000000-0000-0000-0000-000000000000'::uuid));

CREATE TABLE api_usage_hourly (
  id uuid NOT NULL DEFAULT gen_random_uuid(),
  workspace_id uuid NOT NULL,
  hour timestamptz NOT NULL CHECK (hour = date_trunc('hour', hour AT TIME ZONE 'UTC') AT TIME ZONE 'UTC'),
  credential_kind text NOT NULL CHECK (credential_kind IN ('api_key', 'oauth', 'app_user', 'anonymous')),
  credential_id uuid NOT NULL,
  user_id uuid,
  endpoint text NOT NULL,
  requests int NOT NULL DEFAULT 0,
  cost bigint NOT NULL DEFAULT 0,
  max_cost int NOT NULL DEFAULT 0,
  throttled int NOT NULL DEFAULT 0,
  errors int NOT NULL DEFAULT 0,
  deprecated_calls int NOT NULL DEFAULT 0,
  PRIMARY KEY (workspace_id, hour, credential_kind, credential_id, endpoint),
  UNIQUE (workspace_id, id)
);
CREATE INDEX ix_api_usage_hourly_user ON api_usage_hourly (workspace_id, user_id, hour DESC);

CREATE TABLE feature_flags (
  id uuid PRIMARY KEY,
  key text NOT NULL,
  workspace_id uuid,
  is_enabled boolean NOT NULL DEFAULT false,
  rollout_percent smallint NOT NULL DEFAULT 100 CHECK (rollout_percent BETWEEN 0 AND 100),
  payload jsonb NOT NULL DEFAULT '{}',
  description text,
  expires_at timestamptz,
  updated_by_id uuid,
  created_at timestamptz NOT NULL DEFAULT now(),
  updated_at timestamptz NOT NULL DEFAULT now(),
  UNIQUE (workspace_id, id)
);
CREATE UNIQUE INDEX uq_feature_flags_key ON feature_flags (key, coalesce(workspace_id, '00000000-0000-0000-0000-000000000000'::uuid));

CREATE TABLE instance_config (
  key text PRIMARY KEY,
  value jsonb,
  value_enc bytea,
  value_dek_wrapped bytea,
  value_kek_id text,
  is_secret boolean NOT NULL DEFAULT false,
  is_public boolean NOT NULL DEFAULT false,
  value_schema jsonb NOT NULL,
  source text NOT NULL DEFAULT 'default' CHECK (source IN ('default', 'db', 'env')),
  description text NOT NULL,
  version int NOT NULL DEFAULT 1,
  updated_by_id uuid,
  updated_at timestamptz NOT NULL DEFAULT now(),
  CHECK (NOT is_secret OR value IS NULL)
);

-- the five plan keys of 13.1 (workspace_plans.plan_key defaults to 'free' and references them); ranks are not in the spec text: ascending by tier
INSERT INTO plans (key, name, rank, is_public) VALUES
  ('free', 'Free', 1, true),
  ('pro', 'Pro', 2, true),
  ('plus', 'Plus', 3, true),
  ('enterprise', 'Enterprise', 4, true),
  ('internal', 'Internal', 5, false);

ALTER TABLE jobs ENABLE ROW LEVEL SECURITY;
ALTER TABLE jobs FORCE ROW LEVEL SECURITY;
CREATE POLICY ws_isolation ON jobs USING (workspace_id = nullif(current_setting('app.workspace_id', true), '')::uuid) WITH CHECK (workspace_id = nullif(current_setting('app.workspace_id', true), '')::uuid);
ALTER TABLE daily_job_runs ENABLE ROW LEVEL SECURITY;
ALTER TABLE daily_job_runs FORCE ROW LEVEL SECURITY;
CREATE POLICY ws_isolation ON daily_job_runs USING (workspace_id = nullif(current_setting('app.workspace_id', true), '')::uuid) WITH CHECK (workspace_id = nullif(current_setting('app.workspace_id', true), '')::uuid);
ALTER TABLE idempotency_keys ENABLE ROW LEVEL SECURITY;
ALTER TABLE idempotency_keys FORCE ROW LEVEL SECURITY;
CREATE POLICY ws_isolation ON idempotency_keys USING (workspace_id = nullif(current_setting('app.workspace_id', true), '')::uuid) WITH CHECK (workspace_id = nullif(current_setting('app.workspace_id', true), '')::uuid);
ALTER TABLE workspace_plans ENABLE ROW LEVEL SECURITY;
ALTER TABLE workspace_plans FORCE ROW LEVEL SECURITY;
CREATE POLICY ws_isolation ON workspace_plans USING (workspace_id = nullif(current_setting('app.workspace_id', true), '')::uuid) WITH CHECK (workspace_id = nullif(current_setting('app.workspace_id', true), '')::uuid);
ALTER TABLE workspace_entitlement_overrides ENABLE ROW LEVEL SECURITY;
ALTER TABLE workspace_entitlement_overrides FORCE ROW LEVEL SECURITY;
CREATE POLICY ws_isolation ON workspace_entitlement_overrides USING (workspace_id = nullif(current_setting('app.workspace_id', true), '')::uuid) WITH CHECK (workspace_id = nullif(current_setting('app.workspace_id', true), '')::uuid);
ALTER TABLE usage_counters ENABLE ROW LEVEL SECURITY;
ALTER TABLE usage_counters FORCE ROW LEVEL SECURITY;
CREATE POLICY ws_isolation ON usage_counters USING (workspace_id = nullif(current_setting('app.workspace_id', true), '')::uuid) WITH CHECK (workspace_id = nullif(current_setting('app.workspace_id', true), '')::uuid);
ALTER TABLE rate_limit_buckets ENABLE ROW LEVEL SECURITY;
ALTER TABLE rate_limit_buckets FORCE ROW LEVEL SECURITY;
CREATE POLICY ws_isolation ON rate_limit_buckets USING (workspace_id = nullif(current_setting('app.workspace_id', true), '')::uuid) WITH CHECK (workspace_id = nullif(current_setting('app.workspace_id', true), '')::uuid);
ALTER TABLE rate_limit_overrides ENABLE ROW LEVEL SECURITY;
ALTER TABLE rate_limit_overrides FORCE ROW LEVEL SECURITY;
CREATE POLICY ws_isolation ON rate_limit_overrides USING (workspace_id = nullif(current_setting('app.workspace_id', true), '')::uuid) WITH CHECK (workspace_id = nullif(current_setting('app.workspace_id', true), '')::uuid);
ALTER TABLE api_usage_hourly ENABLE ROW LEVEL SECURITY;
ALTER TABLE api_usage_hourly FORCE ROW LEVEL SECURITY;
CREATE POLICY ws_isolation ON api_usage_hourly USING (workspace_id = nullif(current_setting('app.workspace_id', true), '')::uuid) WITH CHECK (workspace_id = nullif(current_setting('app.workspace_id', true), '')::uuid);
ALTER TABLE feature_flags ENABLE ROW LEVEL SECURITY;
ALTER TABLE feature_flags FORCE ROW LEVEL SECURITY;
CREATE POLICY ws_isolation ON feature_flags USING (workspace_id = nullif(current_setting('app.workspace_id', true), '')::uuid) WITH CHECK (workspace_id = nullif(current_setting('app.workspace_id', true), '')::uuid);

REVOKE ALL ON job_kinds, jobs, daily_job_runs, idempotency_keys, plans, feature_registry, plan_entitlements, workspace_plans, workspace_entitlement_overrides,
  usage_counters, rate_limit_buckets, rate_limit_overrides, api_usage_hourly, feature_flags, instance_config FROM PUBLIC;
