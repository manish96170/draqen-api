-- +module: billing
-- +phase: expand
-- Owner: F25 (unit F25-U01, F25 doc section 3.2; row name 0002_registry_additions). The delta of the F25 registry requests that the platform seeds (20260101000300, 20260101000310) do not already hold.
-- Already on main, so not repeated: feature_registry.lock_mode, the key members_all_admin and its plan rows, usage_counters metrics issues_active and teams_active, workspace_plans.cancel_effective_at
-- and grace_days, and the instance_config keys billing.provider, billing.currency, billing.trueup_basis, billing.credit_removed_seats and licence.grace_days.
-- Added: instance_config addons.expiry_warn_days = 7. Not seeded because the doc states no value (OPEN item of the PR): billing.prices and billing.addon_prices (provider price ids per deployment),
-- instance.id (generated at first boot) and deployment.mode (set per deployment).
-- NOT changed (OPEN item of the PR): docs.collab has lock_mode write_block and licensable false on main, 3.2 asks for hide and true. definerlint refuses an UPDATE of feature_registry in a migration, so the edit belongs to lane A in the platform seeds.
-- Idempotent: ON CONFLICT DO NOTHING, so a rerun or a populated database never overwrites a value an operator changed.
-- +goose Up
INSERT INTO instance_config (key, value, is_public, value_schema, description) VALUES
  ('addons.expiry_warn_days', '7'::jsonb, false, '{"type": "integer", "minimum": 1}'::jsonb, 'Days before an add-on expires that the expiring warning is sent (F25 7.12).')
ON CONFLICT (key) DO NOTHING;
