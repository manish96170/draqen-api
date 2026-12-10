-- One workspace of the identity fixture: :WS: is replaced by the workspace uuid literal. Every id is md5(workspace || tag)::uuid so two workspaces never share a row.
INSERT INTO users (id, kind, email, name, claimed_at) VALUES
  (md5(':WS:' || 'u1')::uuid, 'human', 'owner-:WS:@example.test', 'Owner', now()), (md5(':WS:' || 'u2')::uuid, 'human', 'guest-:WS:@example.test', 'Guest', now()),
  (md5(':WS:' || 'u3')::uuid, 'app', NULL, 'App', now());
INSERT INTO workspaces (id, slug, name, mode, security_policy, created_by_id) VALUES (':WS:', 'w-' || replace(':WS:', '-', ''), 'W', 'cross_company', '{"v": 1}', md5(':WS:' || 'u1')::uuid);
INSERT INTO organizations (id, slug, name) VALUES (md5(':WS:' || 'o1')::uuid, 'o1-' || replace(':WS:', '-', ''), 'O1'), (md5(':WS:' || 'o2')::uuid, 'o2-' || replace(':WS:', '-', ''), 'O2');
INSERT INTO workspace_organizations (workspace_id, organization_id) VALUES (':WS:', md5(':WS:' || 'o1')::uuid), (':WS:', md5(':WS:' || 'o2')::uuid);
INSERT INTO roles (id, workspace_id, system_key, name, member_type, sort_key, is_protected) VALUES
  (md5(':WS:' || 'r_owner')::uuid, ':WS:', 'owner', 'Owner', 'internal', 'a', true), (md5(':WS:' || 'r_dev')::uuid, ':WS:', 'developer', 'Developer', 'internal', 'b', false),
  (md5(':WS:' || 'r_guest')::uuid, ':WS:', 'guest', 'Guest', 'guest', 'c', false);
INSERT INTO workspace_members (id, workspace_id, user_id, member_type, role_id, expires_at, joined_at) VALUES
  (md5(':WS:' || 'm1')::uuid, ':WS:', md5(':WS:' || 'u1')::uuid, 'internal', md5(':WS:' || 'r_owner')::uuid, NULL, now()),
  (md5(':WS:' || 'm2')::uuid, ':WS:', md5(':WS:' || 'u2')::uuid, 'guest', md5(':WS:' || 'r_guest')::uuid, now() + interval '30 days', now()),
  (md5(':WS:' || 'm3')::uuid, ':WS:', md5(':WS:' || 'u3')::uuid, 'internal', md5(':WS:' || 'r_dev')::uuid, NULL, now());
INSERT INTO role_permissions (id, workspace_id, role_id, permission, effect, created_by_id) VALUES (md5(':WS:' || 'rp1')::uuid, ':WS:', md5(':WS:' || 'r_owner')::uuid, 'role.manage', 'allow', md5(':WS:' || 'u1')::uuid);
INSERT INTO auth_realms (id, workspace_id, name, member_type, provider, issuer, audience) VALUES
  (md5(':WS:' || 'realm1')::uuid, ':WS:', 'Staff', 'internal', 'local', NULL, NULL), (md5(':WS:' || 'realm2')::uuid, ':WS:', 'Sso', 'internal', 'saml', 'https://idp.example.test/' || ':WS:', 'sp-:WS:');
INSERT INTO saml_realm_config (realm_id, workspace_id, idp_entity_id, idp_sso_url, sp_entity_id, acs_url, attribute_map) VALUES (md5(':WS:' || 'realm2')::uuid, ':WS:', 'e', 'https://idp.example.test/sso', 'sp-:WS:', 'https://x.example.test/acs', '{"v": 1}');
INSERT INTO saml_certificates (id, workspace_id, realm_id, use, cert_pem, fingerprint_sha256, not_before, not_after) VALUES (md5(':WS:' || 'cert1')::uuid, ':WS:', md5(':WS:' || 'realm2')::uuid, 'idp', 'pem', 'fp-:WS:', now(), now() + interval '1 year');
INSERT INTO auth_challenges (id, workspace_id, realm_id, email, purpose, code_hash, expires_at) VALUES (md5(':WS:' || 'ch1')::uuid, ':WS:', md5(':WS:' || 'realm1')::uuid, 'a@example.test', 'magic_link', decode(md5(':WS:' || 'ch1'), 'hex'), now() + interval '10 minutes');
INSERT INTO user_sessions (id, workspace_id, user_id, realm_id, session_key) VALUES (md5(':WS:' || 's1')::uuid, ':WS:', md5(':WS:' || 'u1')::uuid, md5(':WS:' || 'realm1')::uuid, decode(md5(':WS:' || 's1'), 'hex'));
INSERT INTO session_refresh_tokens (id, workspace_id, session_id, family_id, token_hash, expires_at) VALUES (md5(':WS:' || 'srt1')::uuid, ':WS:', md5(':WS:' || 's1')::uuid, md5(':WS:' || 'fam')::uuid, decode(md5(':WS:' || 'srt1'), 'hex'), now() + interval '1 day');
INSERT INTO domain_join_rules (id, workspace_id, domain, member_type, role_id) VALUES (md5(':WS:' || 'dj1')::uuid, ':WS:', 'example.test', 'internal', md5(':WS:' || 'r_dev')::uuid);
INSERT INTO invitations (id, workspace_id, email, member_type, role_id, token_hash, invited_by_id) VALUES (md5(':WS:' || 'inv1')::uuid, ':WS:', 'new@example.test', 'internal', md5(':WS:' || 'r_dev')::uuid, decode(md5(':WS:' || 'inv1'), 'hex'), md5(':WS:' || 'u1')::uuid);
INSERT INTO teams (id, workspace_id, key, name, sort_key, organization_id) VALUES (md5(':WS:' || 't1')::uuid, ':WS:', 'ENG', 'Eng', 'a', md5(':WS:' || 'o1')::uuid), (md5(':WS:' || 't2')::uuid, ':WS:', 'OPS', 'Ops', 'b', NULL);
INSERT INTO invitation_teams (workspace_id, invitation_id, team_id) VALUES (':WS:', md5(':WS:' || 'inv1')::uuid, md5(':WS:' || 't1')::uuid);
INSERT INTO team_key_aliases (id, workspace_id, team_id, key) VALUES (md5(':WS:' || 'ka1')::uuid, ':WS:', md5(':WS:' || 't1')::uuid, 'OLD');
INSERT INTO team_closure (workspace_id, ancestor_id, descendant_id, depth) VALUES (':WS:', md5(':WS:' || 't1')::uuid, md5(':WS:' || 't1')::uuid, 0);
INSERT INTO team_members (workspace_id, team_id, user_id) VALUES (':WS:', md5(':WS:' || 't1')::uuid, md5(':WS:' || 'u1')::uuid);
INSERT INTO groups (id, workspace_id, name, organization_id) VALUES (md5(':WS:' || 'g1')::uuid, ':WS:', 'G', NULL);
INSERT INTO group_members (workspace_id, group_id, user_id, member_type) VALUES (':WS:', md5(':WS:' || 'g1')::uuid, md5(':WS:' || 'u1')::uuid, 'internal');
INSERT INTO role_assignments (id, workspace_id, subject_type, user_id, subject_member_type, role_id, scope_type, scope_id) VALUES
  (md5(':WS:' || 'ra1')::uuid, ':WS:', 'user', md5(':WS:' || 'u3')::uuid, 'internal', md5(':WS:' || 'r_dev')::uuid, 'team', md5(':WS:' || 't1')::uuid);
INSERT INTO oauth_apps (id, workspace_id, client_id, name, redirect_uris, created_by_id) VALUES (md5(':WS:' || 'app1')::uuid, ':WS:', 'dqc_:WS:', 'App', '{https://x.example.test/cb}', md5(':WS:' || 'u1')::uuid);
INSERT INTO app_users (id, workspace_id, user_id, oauth_app_id, name, created_by_id) VALUES (md5(':WS:' || 'au1')::uuid, ':WS:', md5(':WS:' || 'u3')::uuid, md5(':WS:' || 'app1')::uuid, 'App', md5(':WS:' || 'u1')::uuid);
INSERT INTO api_keys (id, workspace_id, owner_user_id, name, prefix, key_hash, created_by_id) VALUES (md5(':WS:' || 'k1')::uuid, ':WS:', md5(':WS:' || 'u1')::uuid, 'K', 'abcd1234', decode(md5(':WS:' || 'k1'), 'hex'), md5(':WS:' || 'u1')::uuid);
INSERT INTO api_key_teams (workspace_id, api_key_id, team_id) VALUES (':WS:', md5(':WS:' || 'k1')::uuid, md5(':WS:' || 't1')::uuid);
INSERT INTO oauth_grants (id, workspace_id, oauth_app_id, actor, grantor_user_id, acting_user_id, scopes) VALUES (md5(':WS:' || 'gr1')::uuid, ':WS:', md5(':WS:' || 'app1')::uuid, 'user', md5(':WS:' || 'u1')::uuid, md5(':WS:' || 'u1')::uuid, '{read}');
INSERT INTO oauth_auth_codes (code_hash, workspace_id, oauth_app_id, grantor_user_id, actor, scopes, redirect_uri, code_challenge, expires_at) VALUES (decode(md5(':WS:' || 'code1'), 'hex'), ':WS:', md5(':WS:' || 'app1')::uuid, md5(':WS:' || 'u1')::uuid, 'user', '{read}', 'https://x.example.test/cb', 'c', now() + interval '1 minute');
INSERT INTO oauth_tokens (id, workspace_id, grant_id, kind, token_hash, expires_at) VALUES (md5(':WS:' || 'tok1')::uuid, ':WS:', md5(':WS:' || 'gr1')::uuid, 'access', decode(md5(':WS:' || 'tok1'), 'hex'), now() + interval '1 hour');
INSERT INTO oauth_auth_requests (id, workspace_id, request_hash, oauth_app_id, params, expires_at) VALUES (md5(':WS:' || 'oar1')::uuid, ':WS:', decode(md5(':WS:' || 'oar1'), 'hex'), md5(':WS:' || 'app1')::uuid, '{}', now() + interval '10 minutes');
INSERT INTO access_requests (id, workspace_id, requester_user_id, resource_type, reason) VALUES (md5(':WS:' || 'ar1')::uuid, ':WS:', md5(':WS:' || 'u3')::uuid, 'team', 'please');
INSERT INTO elevations (id, workspace_id, user_id, role_id, reason, expires_at) VALUES (md5(':WS:' || 'el1')::uuid, ':WS:', md5(':WS:' || 'u3')::uuid, md5(':WS:' || 'r_dev')::uuid, 'why', now() + interval '1 hour');
INSERT INTO view_as_sessions (id, workspace_id, admin_user_id, target_kind, target_user_id, target_member_type, expires_at, jti) VALUES (md5(':WS:' || 'va1')::uuid, ':WS:', md5(':WS:' || 'u1')::uuid, 'user', md5(':WS:' || 'u2')::uuid, 'guest', now() + interval '1 hour', 'jti-:WS:');
INSERT INTO access_reviews (id, workspace_id, period_start, period_end) VALUES (md5(':WS:' || 'rev1')::uuid, ':WS:', now() - interval '90 days', now());
-- the issue of the share and the issue of the config fixture exist since F04-U50 (foreign key of issue_shares and field_change_backups); the status st1 of the workflow wf1 (module workflow) is created just below
INSERT INTO issue_types (id, workspace_id, key, name, plural_name) VALUES (md5(':WS:' || 'it1')::uuid, ':WS:', 'bug', '{"en": "Bug"}', '{"en": "Bugs"}');
-- since F06-01 the status guard checks the workflow: one workflow wf1 with a status per category, bound to the type it1 in the team t1
INSERT INTO workflows (id, workspace_id, name_i18n, name_default, seed_key) VALUES (md5(':WS:' || 'wf1')::uuid, ':WS:', '{"en": "Software"}', 'Software', 'software');
INSERT INTO statuses (id, workspace_id, workflow_id, name_i18n, name_default, category, is_default, sort_key) VALUES
  (md5(':WS:' || 'st1')::uuid, ':WS:', md5(':WS:' || 'wf1')::uuid, '{"en": "Backlog"}', 'Backlog', 'backlog', true, 'a'),
  (md5(':WS:' || 'st2')::uuid, ':WS:', md5(':WS:' || 'wf1')::uuid, '{"en": "In progress"}', 'In progress', 'started', false, 'b'),
  (md5(':WS:' || 'st3')::uuid, ':WS:', md5(':WS:' || 'wf1')::uuid, '{"en": "Done"}', 'Done', 'completed', false, 'c'),
  (md5(':WS:' || 'st4')::uuid, ':WS:', md5(':WS:' || 'wf1')::uuid, '{"en": "Canceled"}', 'Canceled', 'canceled', false, 'd'),
  (md5(':WS:' || 'st5')::uuid, ':WS:', md5(':WS:' || 'wf1')::uuid, '{"en": "Todo"}', 'Todo', 'unstarted', false, 'e');
INSERT INTO team_issue_types (workspace_id, team_id, issue_type_id, workflow_id) VALUES (':WS:', md5(':WS:' || 't1')::uuid, md5(':WS:' || 'it1')::uuid, md5(':WS:' || 'wf1')::uuid);
INSERT INTO issues (id, workspace_id, team_id, number, issue_type_id, title, status_id, status_category, sort_key) VALUES
  (md5(':WS:' || 'issue1')::uuid, ':WS:', md5(':WS:' || 't1')::uuid, 90, md5(':WS:' || 'it1')::uuid, 'Shared', md5(':WS:' || 'st1')::uuid, 'backlog', 'z'),
  (md5(':WS:' || 'is1')::uuid, ':WS:', md5(':WS:' || 't1')::uuid, 91, md5(':WS:' || 'it1')::uuid, 'Login fails', md5(':WS:' || 'st2')::uuid, 'started', 'a'),
  (md5(':WS:' || 'ix1')::uuid, ':WS:', md5(':WS:' || 't1')::uuid, 94, md5(':WS:' || 'it1')::uuid, 'Spare 1', md5(':WS:' || 'st1')::uuid, 'backlog', 'y'),
  (md5(':WS:' || 'ix2')::uuid, ':WS:', md5(':WS:' || 't1')::uuid, 95, md5(':WS:' || 'it1')::uuid, 'Spare 2', md5(':WS:' || 'st1')::uuid, 'backlog', 'x');
INSERT INTO issue_shares (id, workspace_id, issue_id, user_id, created_by_id) VALUES (md5(':WS:' || 'sh1')::uuid, ':WS:', md5(':WS:' || 'issue1')::uuid, md5(':WS:' || 'u2')::uuid, md5(':WS:' || 'u1')::uuid);
INSERT INTO organization_grants (id, workspace_id, grantor_org_id, grantee_org_id, scope_type, scope_id, granted_by_id) VALUES (md5(':WS:' || 'og1')::uuid, ':WS:', md5(':WS:' || 'o1')::uuid, md5(':WS:' || 'o2')::uuid, 'team', md5(':WS:' || 't1')::uuid, md5(':WS:' || 'u1')::uuid);
INSERT INTO invitations (id, workspace_id, email, member_type, role_id, token_hash, invited_by_id, member_expires_at) VALUES (md5(':WS:' || 'ginv1')::uuid, ':WS:', 'guest-invite@example.test', 'guest', md5(':WS:' || 'r_guest')::uuid, decode(md5(':WS:' || 'ginv1'), 'hex'), md5(':WS:' || 'u1')::uuid, now() + interval '30 days');
INSERT INTO invitation_shares (id, workspace_id, invitation_id, issue_id, level) VALUES (md5(':WS:' || 'ishare1')::uuid, ':WS:', md5(':WS:' || 'ginv1')::uuid, md5(':WS:' || 'issue1')::uuid, 'view');
INSERT INTO access_review_items (id, workspace_id, review_id, kind, user_id, role_id, detail) VALUES (md5(':WS:' || 'item1')::uuid, ':WS:', md5(':WS:' || 'rev1')::uuid, 'member', md5(':WS:' || 'u1')::uuid, md5(':WS:' || 'r_dev')::uuid, '{"v": 1}');
