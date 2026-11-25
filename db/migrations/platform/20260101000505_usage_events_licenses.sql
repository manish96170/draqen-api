-- +module: platform
-- +phase: expand
-- Owner: F00 (U88). Two tables data-model 06 specifies (0003_plans_usage, 2968) that U81 left out: usage_events (13.9a, the idempotent store of
-- the usage.limit_* threshold events) and licenses (13.6, instance table). Additive: nothing existing is altered.
-- usage_events is a tenant table: RLS (ENABLE and FORCE) with the DEC-1 policy and UNIQUE (workspace_id, id); the unique key
-- (workspace_id, metric, period_start, kind) makes a crossing insert idempotent. Grants belong to the roles migration (DEC-1).
-- licenses is SYS-ONLY and has no workspace_id: no tenant policy, no PUBLIC grant. Verification of the signed payload is the licensing owner (F25).
-- +goose Up

CREATE TABLE usage_events (
  id uuid NOT NULL DEFAULT gen_random_uuid(),
  workspace_id uuid NOT NULL,
  metric text NOT NULL,
  period_start date NOT NULL,
  kind text NOT NULL CHECK (kind IN ('warning_80', 'warning_95', 'limit_reached', 'limit_cleared')),
  used bigint NOT NULL,
  limit_value bigint,
  behavior text NOT NULL CHECK (behavior IN ('paused', 'blocked', 'throttled')),
  created_at timestamptz NOT NULL DEFAULT now(),
  updated_at timestamptz NOT NULL DEFAULT now(),
  PRIMARY KEY (id),
  UNIQUE (workspace_id, id),
  UNIQUE (workspace_id, metric, period_start, kind)
);

CREATE TABLE licenses (
  id uuid PRIMARY KEY DEFAULT gen_random_uuid(),
  license_id text NOT NULL UNIQUE,
  customer text NOT NULL,
  instance_id text,
  payload jsonb NOT NULL,
  signature bytea NOT NULL,
  public_key_id text NOT NULL,
  raw text NOT NULL,
  status text NOT NULL CHECK (status IN ('active', 'expired', 'invalid', 'superseded')),
  installed_by_id uuid,
  installed_at timestamptz NOT NULL DEFAULT now(),
  verified_at timestamptz NOT NULL DEFAULT now()
);
CREATE UNIQUE INDEX ux_licenses_active ON licenses (status) WHERE status = 'active';

ALTER TABLE usage_events ENABLE ROW LEVEL SECURITY;
ALTER TABLE usage_events FORCE ROW LEVEL SECURITY;
CREATE POLICY ws_isolation ON usage_events USING (workspace_id = nullif(current_setting('app.workspace_id', true), '')::uuid) WITH CHECK (workspace_id = nullif(current_setting('app.workspace_id', true), '')::uuid);

REVOKE ALL ON usage_events, licenses FROM PUBLIC;
