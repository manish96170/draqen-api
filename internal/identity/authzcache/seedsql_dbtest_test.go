//go:build dbtest

package authzcache_test

// seedSQL is one workspace; :WS: is the workspace uuid, every id is md5(ws || tag)::uuid so two workspaces never share a row. It runs as the schema
// owner with the tenant GUC set (workspaces and users have no INSERT policy, so their FORCE is lifted for the script and restored at its end).
const seedSQL = `
SELECT set_config('app.workspace_id', ':WS:', false);
ALTER TABLE workspaces NO FORCE ROW LEVEL SECURITY;
ALTER TABLE users NO FORCE ROW LEVEL SECURITY;
INSERT INTO users (id, kind, email, name, claimed_at)
  SELECT md5(':WS:' || t)::uuid, 'human', t || '-:WS:@example.test', t, now() FROM unnest(ARRAY['own','adm','dev','sus','exp','grp','cus','out']) t;
INSERT INTO workspaces (id, slug, name, security_policy) VALUES (':WS:', 'w-' || replace(':WS:', '-', ''), 'W', '{}');
ALTER TABLE workspaces FORCE ROW LEVEL SECURITY;
ALTER TABLE users FORCE ROW LEVEL SECURITY;
INSERT INTO roles (id, workspace_id, system_key, name, member_type, sort_key, is_protected) VALUES
  (md5(':WS:' || 'r_owner')::uuid, ':WS:', 'owner', 'Owner', 'internal', 'a', true),
  (md5(':WS:' || 'r_admin')::uuid, ':WS:', 'admin', 'Admin', 'internal', 'b', false),
  (md5(':WS:' || 'r_dev')::uuid, ':WS:', 'developer', 'Developer', 'internal', 'c', false),
  (md5(':WS:' || 'r_qa')::uuid, ':WS:', NULL, 'QA', 'internal', 'd', false),
  (md5(':WS:' || 'r_cust')::uuid, ':WS:', 'customer_user', 'Customer', 'customer', 'e', false);
INSERT INTO role_permissions (id, workspace_id, role_id, permission, effect, condition)
  SELECT md5(':WS:' || r || p)::uuid, ':WS:', md5(':WS:' || r)::uuid, p, 'allow', NULL
  FROM (VALUES ('r_owner', 'issue.read'), ('r_owner', 'issue.update'), ('r_owner', 'security.level.override'),
    ('r_admin', 'issue.read'), ('r_admin', 'issue.update'), ('r_admin', 'security.level.override'),
    ('r_dev', 'issue.read'), ('r_qa', 'issue.update'), ('r_cust', 'issue.read')) v(r, p);
INSERT INTO role_permissions (id, workspace_id, role_id, permission, effect, condition)
  VALUES (md5(':WS:' || 'rp_own')::uuid, ':WS:', md5(':WS:' || 'r_qa')::uuid, 'comment.create.internal', 'allow', '{"v":1,"all":[{"op":"own_only"}]}');
INSERT INTO workspace_members (id, workspace_id, user_id, member_type, role_id, status, joined_at)
  SELECT md5(':WS:' || 'm_' || u)::uuid, ':WS:', md5(':WS:' || u)::uuid, CASE WHEN u = 'cus' THEN 'customer' ELSE 'internal' END,
    md5(':WS:' || CASE u WHEN 'own' THEN 'r_owner' WHEN 'adm' THEN 'r_admin' WHEN 'cus' THEN 'r_cust' ELSE 'r_dev' END)::uuid,
    CASE WHEN u = 'sus' THEN 'suspended' ELSE 'active' END, now()
  FROM unnest(ARRAY['own','adm','dev','sus','exp','grp','cus']) u;
INSERT INTO groups (id, workspace_id, name, archived_at) VALUES (md5(':WS:' || 'g1')::uuid, ':WS:', 'G1', NULL), (md5(':WS:' || 'g2')::uuid, ':WS:', 'G2', now());
INSERT INTO group_members (workspace_id, group_id, user_id, member_type)
  VALUES (':WS:', md5(':WS:' || 'g1')::uuid, md5(':WS:' || 'grp')::uuid, 'internal'), (':WS:', md5(':WS:' || 'g2')::uuid, md5(':WS:' || 'grp')::uuid, 'internal');
INSERT INTO role_assignments (id, workspace_id, subject_type, user_id, group_id, subject_member_type, role_id, expires_at) VALUES
  (md5(':WS:' || 'a_expired')::uuid, ':WS:', 'user', md5(':WS:' || 'exp')::uuid, NULL, 'internal', md5(':WS:' || 'r_admin')::uuid, now() - interval '1 hour'),
  (md5(':WS:' || 'a_live')::uuid, ':WS:', 'user', md5(':WS:' || 'exp')::uuid, NULL, 'internal', md5(':WS:' || 'r_qa')::uuid, now() + interval '1 hour'),
  (md5(':WS:' || 'a_group')::uuid, ':WS:', 'group', NULL, md5(':WS:' || 'g1')::uuid, 'internal', md5(':WS:' || 'r_qa')::uuid, NULL),
  (md5(':WS:' || 'a_archived')::uuid, ':WS:', 'group', NULL, md5(':WS:' || 'g2')::uuid, 'internal', md5(':WS:' || 'r_admin')::uuid, NULL);
`
