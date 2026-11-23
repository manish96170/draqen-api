INSERT INTO feature_flags (key, workspace_id, is_enabled, rollout_percent, expires_at) VALUES
  ('f21.sync_two_way', NULL, false, 100, NULL),
  ('soon.gone', NULL, false, 100, '2026-12-01T00:00:00Z'),
  ('(paren, comma)', NULL, false, 100, NULL),
  ('platform.relay_inproc_kick', NULL, true, 100, NULL);
INSERT INTO feature_flags (key) VALUES ('defaults.off');
INSERT INTO other_table (key, is_enabled) VALUES ('x', true);
