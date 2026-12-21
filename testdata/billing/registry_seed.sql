-- Operator edits of a populated instance, applied BEFORE the F25 registry migrations run (tests/roles/billing_registry_dbtest_test.go).
-- The migrations must keep every value below.
INSERT INTO instance_config (key, value, is_public, value_schema, description) VALUES
  ('addons.expiry_warn_days', '14'::jsonb, false, '{"type": "integer", "minimum": 1}'::jsonb, 'operator value')
ON CONFLICT (key) DO NOTHING;
UPDATE instance_config SET value = '"eur"'::jsonb, version = version + 1 WHERE key = 'billing.currency';
UPDATE instance_config SET value = '"manual"'::jsonb, version = version + 1 WHERE key = 'billing.provider';
