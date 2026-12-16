-- +module: billing
-- +phase: expand
-- Owner: F25 (unit F25-U01, F25 doc section 3.1 item 1; row name 0001_instance_health_state). instance_health_state is an INSTANCE table: one row per health component, no workspace_id and no RLS.
-- Writer: draqen_system (the health probe job), column limited: SELECT, INSERT, and UPDATE of status, detail, since and checked_at (the component key is never rewritten). No row is seeded, the probe
-- inserts a component when it first reports it. PUBLIC and draqen_app hold nothing, so no tenant can read the table.
-- NOT granted here (OPEN item of the PR): SELECT for draqen_instance. The doc gives that role read access, but it is a cluster object of lane A that deploy/sql/draqen_roles.sql does not create yet, so a
-- GRANT would fail on every database. The grant belongs to the unit that adds the role.
-- +goose Up
CREATE TABLE instance_health_state (
  component text PRIMARY KEY CHECK (component IN ('db', 'queue', 'storage', 'email', 'realtime', 'outbox', 'jobs', 'licence', 'partitions', 'billing_provider')),
  status text NOT NULL CHECK (status IN ('ok', 'degraded', 'down', 'unknown')),
  detail jsonb NOT NULL DEFAULT '{}'::jsonb,
  since timestamptz NOT NULL DEFAULT now(),
  checked_at timestamptz NOT NULL DEFAULT now()
);

REVOKE ALL ON instance_health_state FROM PUBLIC;
GRANT SELECT, INSERT ON instance_health_state TO draqen_system;
GRANT UPDATE (status, detail, since, checked_at) ON instance_health_state TO draqen_system;
