-- +module: platform
-- +phase: expand
-- Owner: F00 (lane A), routed from lane D (F14). jobs-and-schedulers 11 and data-model 06b list the nightly job customer.counters_reconcile, which the seed 20260101000310 does not carry.
-- That file is applied and immutable, so this forward-only migration adds the one row. The sanctioned form is an insert that does nothing on conflict: definerlint recognises INSERT and refuses UPDATE of seeded data.
-- Columns mirror customer.demand_reconcile (queue jobs-bulk, run_mode queued, max_attempts 5, timeout_s 960, no dry run, no event kind). schedule_class stays NULL. No job_schedules row is seeded here (F27 owns schedules).
-- Idempotent: an operator change to an existing row is never overwritten.
-- +goose Up
INSERT INTO job_kinds (key, queue, owner_domain, cadence, schedule_class, run_mode, max_attempts, timeout_s, supports_dry_run, event_kind, description) VALUES
  ('customer.counters_reconcile', 'jobs-bulk', '05', 'nightly', NULL, 'queued', 5, 960, false, NULL, 'nightly counters reconcile')
ON CONFLICT (key) DO NOTHING;
