-- +module config
INSERT INTO feature_flags (key, workspace_id, is_enabled, rollout_percent, expires_at)
VALUES
  ('f21.sync_two_way', NULL, true, 100, NULL),
  ('old.beta', NULL, false, 100, '2026-03-01T00:00:00Z'),
  ('platform.ratelimit_enforce', NULL, true, 100, NULL);
INSERT INTO public.feature_flags (key, is_enabled) VALUES ('mcp.enabled', TRUE);
INSERT INTO feature_flags (key, is_enabled) VALUES ('broken', false, 1);
