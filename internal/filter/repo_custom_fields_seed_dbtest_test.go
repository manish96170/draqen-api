//go:build dbtest

package filter_test

const seedSQL = `
SELECT set_config('app.workspace_id', ':WS:', false);
ALTER TABLE workspaces NO FORCE ROW LEVEL SECURITY;
INSERT INTO workspaces (id, slug, name, security_policy) VALUES (':WS:', 'w-' || replace(':WS:', '-', ''), 'W', '{}');
ALTER TABLE workspaces FORCE ROW LEVEL SECURITY;
INSERT INTO custom_field_defs (id, workspace_id, key, type, name_i18n, sort_key, entity_type) VALUES
  (md5(':WS:b')::uuid, ':WS:', 'b_area', 'select', '{"en":"B"}', 'b', 'issue'),
  (md5(':WS:a')::uuid, ':WS:', 'a_score', 'number', '{"en":"A"}', 'a', 'issue'),
  (md5(':WS:p')::uuid, ':WS:', 'p_only', 'text', '{"en":"P"}', 'a', 'project'),
  (md5(':WS:h')::uuid, ':WS:', 'h_hidden', 'text', '{"en":"H"}', 'c', 'issue'),
  (md5(':WS:x')::uuid, ':WS:', 'x_old', 'text', '{"en":"X"}', 'd', 'issue'),
  (md5(':WS:f')::uuid, ':WS:', 'f_file', 'file', '{"en":"F"}', 'e', 'issue');
UPDATE custom_field_defs SET archived_at = now() WHERE key = 'x_old';
INSERT INTO custom_field_options (id, workspace_id, field_id, key, label_i18n, sort_key) VALUES
  (md5(':WS:o2')::uuid, ':WS:', md5(':WS:b')::uuid, 'two', '{"en":"2"}', 'b'), (md5(':WS:o1')::uuid, ':WS:', md5(':WS:b')::uuid, 'one', '{"en":"1"}', 'a');
INSERT INTO field_configs (id, workspace_id, custom_field_id, is_visible) VALUES (md5(':WS:c')::uuid, ':WS:', md5(':WS:h')::uuid, false);
`
