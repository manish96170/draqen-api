//go:build dbtest

package security

// F02-48: one reviewed seed statement per identity tenant table (see identity_seed_test.go).
var identityPlans = map[string]plan{
	"workspace_members": {sql: `INSERT INTO public.workspace_members (id, workspace_id, user_id, member_type, role_id) SELECT gen_random_uuid(), ` + idW + `, ` + idP("u3") + `, 'internal', ` + idP("rdev") + ` RETURNING true`},
	"roles":             {sql: `INSERT INTO public.roles (id, workspace_id, name, member_type, sort_key) SELECT gen_random_uuid(), ` + idW + `, md5(random()::text), 'internal', 'z' RETURNING true`},
	"role_permissions":  {sql: `INSERT INTO public.role_permissions (id, workspace_id, role_id, permission, effect) SELECT gen_random_uuid(), ` + idW + `, ` + idP("rdev") + `, 'sec.probe.read', 'allow' RETURNING true`},
	"teams":             {sql: `INSERT INTO public.teams (id, workspace_id, key, name, sort_key) SELECT gen_random_uuid(), ` + idW + `, 'SEC2', 'T', 'z' RETURNING true`},
	"team_closure":      {sql: `INSERT INTO public.team_closure (workspace_id, ancestor_id, descendant_id, depth) SELECT ` + idW + `, ` + idP("t1") + `, ` + idP("t1") + `, 0 RETURNING true`},
	"team_members":      {sql: `INSERT INTO public.team_members (workspace_id, team_id, user_id) SELECT ` + idW + `, ` + idP("t1") + `, ` + idSU + ` RETURNING true`},
	"team_key_aliases":  {sql: `INSERT INTO public.team_key_aliases (id, workspace_id, team_id, key) SELECT gen_random_uuid(), ` + idW + `, ` + idP("t1") + `, 'OLDK' RETURNING true`},
	"invitation_teams":  {sql: `INSERT INTO public.invitation_teams (workspace_id, invitation_id, team_id) SELECT ` + idW + `, ` + idP("iv") + `, ` + idP("t1") + ` RETURNING true`},
	"invitations": {sql: `INSERT INTO public.invitations (id, workspace_id, email, member_type, role_id, token_hash, invited_by_id) SELECT gen_random_uuid(), ` + idW +
		`, md5(random()::text) || '@example.test', 'internal', ` + idP("rdev") + `, ` + idHash + `, ` + idSU + ` RETURNING true`},
	"groups":        {sql: `INSERT INTO public.groups (id, workspace_id, name) SELECT gen_random_uuid(), ` + idW + `, md5(random()::text) RETURNING true`},
	"group_members": {sql: `INSERT INTO public.group_members (workspace_id, group_id, user_id, member_type) SELECT ` + idW + `, ` + idP("grp") + `, ` + idSU + `, 'internal' RETURNING true`},
	"role_assignments": {sql: `INSERT INTO public.role_assignments (id, workspace_id, subject_type, user_id, subject_member_type, role_id) SELECT gen_random_uuid(), ` + idW +
		`, 'user', ` + idSU + `, 'internal', ` + idP("rdev") + ` RETURNING true`},
	"app_users": {sql: `INSERT INTO public.app_users (id, workspace_id, user_id, name, created_by_id) SELECT gen_random_uuid(), ` + idW + `, ` + idP("uapp") + `, 'Bot', ` + idSU + ` RETURNING true`},
	"api_keys": {sql: `INSERT INTO public.api_keys (id, workspace_id, owner_user_id, name, prefix, key_hash, created_by_id) SELECT gen_random_uuid(), ` + idW + `, ` + idSU +
		`, 'k', 'p', ` + idHash + `, ` + idSU + ` RETURNING true`},
	"api_key_teams": {sql: `INSERT INTO public.api_key_teams (workspace_id, api_key_id, team_id) SELECT ` + idW + `, ` + idP("key1") + `, ` + idP("t1") + ` RETURNING true`},
	"oauth_apps": {sql: `INSERT INTO public.oauth_apps (id, workspace_id, client_id, name, redirect_uris, created_by_id) SELECT gen_random_uuid(), ` + idW +
		`, md5(random()::text), 'App', '{https://example.test/cb}', ` + idSU + ` RETURNING true`},
	"oauth_grants": {sql: `INSERT INTO public.oauth_grants (id, workspace_id, oauth_app_id, actor, grantor_user_id, acting_user_id, scopes, audience) SELECT gen_random_uuid(), ` + idW +
		`, ` + idP("oa") + `, 'user', ` + idSU + `, ` + idSU + `, '{read}', 'mcp' RETURNING true`},
	"oauth_auth_codes": {sql: `INSERT INTO public.oauth_auth_codes (workspace_id, code_hash, oauth_app_id, grantor_user_id, actor, scopes, redirect_uri, code_challenge, expires_at) SELECT ` +
		idW + `, ` + idHash + `, ` + idP("oa") + `, ` + idSU + `, 'user', '{read}', 'https://example.test/cb', 'c', now() + interval '1 minute' RETURNING true`},
	"oauth_tokens": {sql: `INSERT INTO public.oauth_tokens (id, workspace_id, grant_id, kind, token_hash, expires_at) SELECT gen_random_uuid(), ` + idW + `, ` + idP("g1") +
		`, 'access', ` + idHash + `, now() + interval '1 hour' RETURNING true`},
	"oauth_auth_requests": {sql: `INSERT INTO public.oauth_auth_requests (id, workspace_id, request_hash, oauth_app_id, params, expires_at) SELECT gen_random_uuid(), ` + idW + `, ` + idHash +
		`, ` + idP("oa") + `, '{}'::jsonb, now() + interval '10 minutes' RETURNING true`},
	"auth_realms": {sql: `INSERT INTO public.auth_realms (id, workspace_id, name, member_type, provider) SELECT gen_random_uuid(), ` + idW + `, md5(random()::text), 'internal', 'local' RETURNING true`},
	"domain_join_rules": {sql: `INSERT INTO public.domain_join_rules (id, workspace_id, domain, member_type, role_id, mode) SELECT gen_random_uuid(), ` + idW +
		`, 'sec-' || substr(md5(random()::text), 1, 8) || '.test', 'internal', ` + idP("rdev") + `, 'approval' RETURNING true`},
	"user_sessions": {sql: `INSERT INTO public.user_sessions (id, workspace_id, user_id, session_key) SELECT gen_random_uuid(), ` + idW + `, ` + idSU + `, ` + idHash + ` RETURNING true`},
	"session_refresh_tokens": {sql: `INSERT INTO public.session_refresh_tokens (id, workspace_id, session_id, family_id, token_hash, expires_at) SELECT gen_random_uuid(), ` + idW +
		`, ` + idP("s1") + `, gen_random_uuid(), ` + idHash + `, now() + interval '1 day' RETURNING true`},
	"access_requests": {sql: `INSERT INTO public.access_requests (id, workspace_id, requester_user_id, resource_type, reason) SELECT gen_random_uuid(), ` + idW + `, ` + idSU + `, 'team', 'r' RETURNING true`},
	"elevations": {sql: `INSERT INTO public.elevations (id, workspace_id, user_id, role_id, reason, expires_at) SELECT gen_random_uuid(), ` + idW + `, ` + idSU + `, ` + idP("rdev") +
		`, 'r', now() + interval '1 hour' RETURNING true`},
	"view_as_sessions": {sql: `INSERT INTO public.view_as_sessions (id, workspace_id, admin_user_id, target_kind, target_user_id, target_member_type, expires_at, jti) SELECT gen_random_uuid(), ` +
		idW + `, ` + idSU + `, 'user', ` + idSU + `, 'internal', now() + interval '1 hour', md5(random()::text) RETURNING true`},
	"access_reviews": {sql: `INSERT INTO public.access_reviews (id, workspace_id, period_start, period_end) SELECT gen_random_uuid(), ` + idW + `, now() - interval '1 day', now() RETURNING true`},
	"issue_shares":   {sql: `INSERT INTO public.issue_shares (id, workspace_id, issue_id, user_id, created_by_id) SELECT gen_random_uuid(), ` + idW + `, gen_random_uuid(), ` + idP("u2") + `, ` + idSU + ` RETURNING true`},
	"organization_grants": {sql: `INSERT INTO public.organization_grants (id, workspace_id, grantor_org_id, grantee_org_id, scope_type, scope_id, granted_by_id) SELECT gen_random_uuid(), ` + idW +
		`, ` + idOrg1 + `, ` + idOrg2 + `, 'team', ` + idP("t1") + `, ` + idSU + ` RETURNING true`},
	"saml_realm_config": {sql: `INSERT INTO public.saml_realm_config (realm_id, workspace_id, idp_entity_id, idp_sso_url, sp_entity_id, acs_url) SELECT ` + idP("rlsaml") + `, ` + idW +
		`, 'idp', 'https://idp.test/sso', 'sp-' || ` + idW + `::text, 'https://x.test/acs' RETURNING true`},
	"saml_certificates": {sql: `INSERT INTO public.saml_certificates (id, workspace_id, realm_id, use, cert_pem, fingerprint_sha256, not_before, not_after) SELECT gen_random_uuid(), ` + idW +
		`, ` + idP("rlsaml") + `, 'idp', 'pem', md5(random()::text), now(), now() + interval '1 year' RETURNING true`},
	"public.workspace_organizations": {owner: true, sql: `INSERT INTO public.workspace_organizations (workspace_id, organization_id) SELECT ` + idW + `, ` + idOrg3},
	"public.auth_challenges": {owner: true, sql: `INSERT INTO public.auth_challenges (id, workspace_id, realm_id, email, purpose, code_hash, expires_at) SELECT gen_random_uuid(), ` + idW + `, ` + idP("rl") +
		`, 'c@example.test', 'magic_link', ` + idHash + `, now() + interval '10 minutes'`},
}
