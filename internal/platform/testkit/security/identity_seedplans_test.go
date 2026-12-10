//go:build dbtest

package security

import "strings"

// Plan statements of the identity tenant tables: one real INSERT of a new row for the context workspace (a seed must add a row, and the suite replays the statement without a
// valid context to see RLS refuse it). Parents are the rows of the identity prerequisite (md5(workspace || tag), see testdata/identity_prereq.sql) or a CTE that creates a new one.
const (
	w0     = `nullif(current_setting('app.workspace_id', true), '')::uuid`
	rnd    = `md5(random()::text)`
	hash   = `decode(md5(random()::text), 'hex')`
	newKey = `'T' || upper(substr(md5(random()::text), 1, 8))`
)

func pid(tag string) string { return `md5(` + w0 + `::text || '` + tag + `')::uuid` }

// cte is a new role, team, group, invitation, app or realm of the context workspace that the statement after it points at.
func cte(name, table, cols, vals string) string {
	return `WITH ` + name + ` AS (INSERT INTO public.` + table + ` (id, workspace_id, ` + cols + `) VALUES (gen_random_uuid(), ` + w0 + `, ` + vals + `) RETURNING id) `
}

const (
	newRole  = `name, member_type, sort_key`
	newRoleV = rnd + `, 'internal', 'z'`
	user1    = `'00000000-0000-0000-0000-0000000000c9'`
)

var identityPlans = map[string]string{
	"access_requests":     `INSERT INTO public.access_requests (id, workspace_id, requester_user_id, resource_type, resource_key, reason) VALUES (gen_random_uuid(), ` + w0 + `, ` + pid("u3") + `, 'team', ` + rnd + `, 'probe')`,
	"access_review_items": `INSERT INTO public.access_review_items (id, workspace_id, review_id, kind, detail) VALUES (gen_random_uuid(), ` + w0 + `, ` + pid("rev1") + `, 'member', '{}')`,
	"access_reviews":      `INSERT INTO public.access_reviews (id, workspace_id, period_start, period_end) VALUES (gen_random_uuid(), ` + w0 + `, now() - interval '90 days', now())`,
	"api_key_teams": cte("k", "api_keys", "owner_user_id, name, prefix, key_hash, created_by_id", user1+`, 'p', 'p', `+hash+`, `+user1) +
		`INSERT INTO public.api_key_teams (workspace_id, api_key_id, team_id) SELECT ` + w0 + `, id, ` + pid("t2") + ` FROM k`,
	"api_keys": `INSERT INTO public.api_keys (id, workspace_id, owner_user_id, name, prefix, key_hash, created_by_id) VALUES (gen_random_uuid(), ` + w0 + `, ` + user1 + `, 'p', 'p', ` + hash + `, ` + user1 + `)`,
	"app_users": `ALTER TABLE public.users NO FORCE ROW LEVEL SECURITY; SELECT set_config('app.probe_user', gen_random_uuid()::text, true); ` +
		`INSERT INTO public.users (id, kind, name, claimed_at) VALUES (current_setting('app.probe_user')::uuid, 'app', 'probe app', now()); ` +
		`INSERT INTO public.workspace_members (id, workspace_id, user_id, member_type, role_id) VALUES (gen_random_uuid(), ` + w0 + `, current_setting('app.probe_user')::uuid, 'internal', ` + pid("r_dev") + `); ` +
		`INSERT INTO public.app_users (id, workspace_id, user_id, name, created_by_id) VALUES (gen_random_uuid(), ` + w0 + `, current_setting('app.probe_user')::uuid, 'probe', ` + user1 + `); ALTER TABLE public.users FORCE ROW LEVEL SECURITY`,
	"auth_challenges":   `INSERT INTO public.auth_challenges (id, workspace_id, realm_id, email, purpose, code_hash, expires_at) VALUES (gen_random_uuid(), ` + w0 + `, ` + pid("realm1") + `, 'a@example.test', 'magic_link', ` + hash + `, now())`,
	"auth_realms":       `INSERT INTO public.auth_realms (id, workspace_id, name, member_type, provider) VALUES (gen_random_uuid(), ` + w0 + `, ` + rnd + `, 'internal', 'local')`,
	"domain_join_rules": `INSERT INTO public.domain_join_rules (id, workspace_id, domain, member_type, role_id) VALUES (gen_random_uuid(), ` + w0 + `, substr(` + rnd + `, 1, 10) || '.example', 'internal', ` + pid("r_dev") + `)`,
	"elevations":        cte("r", "roles", newRole, newRoleV) + `INSERT INTO public.elevations (id, workspace_id, user_id, role_id, reason, expires_at) SELECT gen_random_uuid(), ` + w0 + `, ` + pid("u3") + `, id, 'probe', now() + interval '1 hour' FROM r`,
	"group_members":     cte("g", "groups", "name", rnd) + `INSERT INTO public.group_members (workspace_id, group_id, user_id, member_type) SELECT ` + w0 + `, id, ` + user1 + `, 'internal' FROM g`,
	"groups":            `INSERT INTO public.groups (id, workspace_id, name) VALUES (gen_random_uuid(), ` + w0 + `, ` + rnd + `)`,
	"invitation_shares": newIssueCTE("i") + `INSERT INTO public.invitation_shares (id, workspace_id, invitation_id, issue_id) SELECT gen_random_uuid(), ` + w0 + `, ` + pid("ginv1") + `, id FROM i`,
	"invitation_teams": cte("i", "invitations", "email, member_type, role_id, token_hash, invited_by_id", rnd+`, 'internal', `+pid("r_dev")+`, `+hash+`, `+user1) +
		`INSERT INTO public.invitation_teams (workspace_id, invitation_id, team_id) SELECT ` + w0 + `, id, ` + pid("t2") + ` FROM i`,
	"invitations":         `INSERT INTO public.invitations (id, workspace_id, email, member_type, role_id, token_hash, invited_by_id) VALUES (gen_random_uuid(), ` + w0 + `, ` + rnd + ` || '@example.test', 'internal', ` + pid("r_dev") + `, ` + hash + `, ` + user1 + `)`,
	"issue_shares":        newIssueCTE("i") + `INSERT INTO public.issue_shares (id, workspace_id, issue_id, user_id, created_by_id) SELECT gen_random_uuid(), ` + w0 + `, id, ` + pid("u2") + `, ` + user1 + ` FROM i`,
	"oauth_apps":          `INSERT INTO public.oauth_apps (id, workspace_id, client_id, name, redirect_uris, created_by_id) VALUES (gen_random_uuid(), ` + w0 + `, 'dqc_' || ` + rnd + `, 'p', '{https://x.example.test/cb}', ` + user1 + `)`,
	"oauth_auth_codes":    `INSERT INTO public.oauth_auth_codes (code_hash, workspace_id, oauth_app_id, grantor_user_id, actor, scopes, redirect_uri, code_challenge, expires_at) VALUES (` + hash + `, ` + w0 + `, ` + pid("app1") + `, ` + user1 + `, 'user', '{read}', 'https://x.example.test/cb', 'c', now())`,
	"oauth_auth_requests": `INSERT INTO public.oauth_auth_requests (id, workspace_id, request_hash, oauth_app_id, params, expires_at) VALUES (gen_random_uuid(), ` + w0 + `, ` + hash + `, ` + pid("app1") + `, '{}', now())`,
	"oauth_grants": cte("a", "oauth_apps", "client_id, name, redirect_uris, created_by_id", `'dqc_' || `+rnd+`, 'p', '{https://x.example.test/cb}', `+user1) +
		`INSERT INTO public.oauth_grants (id, workspace_id, oauth_app_id, actor, grantor_user_id, acting_user_id, scopes) SELECT gen_random_uuid(), ` + w0 + `, id, 'user', ` + user1 + `, ` + user1 + `, '{read}' FROM a`,
	"oauth_tokens":        `INSERT INTO public.oauth_tokens (id, workspace_id, grant_id, kind, token_hash, expires_at) VALUES (gen_random_uuid(), ` + w0 + `, ` + pid("gr1") + `, 'access', ` + hash + `, now())`,
	"organization_grants": `INSERT INTO public.organization_grants (id, workspace_id, grantor_org_id, grantee_org_id, scope_type, scope_id, granted_by_id) VALUES (gen_random_uuid(), ` + w0 + `, ` + pid("o1") + `, ` + pid("o2") + `, 'issue', gen_random_uuid(), ` + user1 + `)`,
	"role_assignments":    cte("r", "roles", newRole, newRoleV) + `INSERT INTO public.role_assignments (id, workspace_id, subject_type, user_id, subject_member_type, role_id) SELECT gen_random_uuid(), ` + w0 + `, 'user', ` + pid("u3") + `, 'internal', id FROM r`,
	"role_permissions":    cte("r", "roles", newRole, newRoleV) + `INSERT INTO public.role_permissions (id, workspace_id, role_id, permission, effect) SELECT gen_random_uuid(), ` + w0 + `, id, 'issue.read', 'allow' FROM r`,
	"roles":               `INSERT INTO public.roles (id, workspace_id, name, member_type, sort_key) VALUES (gen_random_uuid(), ` + w0 + `, ` + rnd + `, 'internal', 'z')`,
	"saml_certificates":   `INSERT INTO public.saml_certificates (id, workspace_id, realm_id, use, cert_pem, fingerprint_sha256, not_before, not_after) VALUES (gen_random_uuid(), ` + w0 + `, ` + pid("realm2") + `, 'idp', 'p', ` + rnd + `, now(), now())`,
	"saml_realm_config": cte("r", "auth_realms", "name, member_type, provider, issuer, audience", rnd+`, 'internal', 'saml', `+rnd+`, `+rnd) +
		`INSERT INTO public.saml_realm_config (realm_id, workspace_id, idp_entity_id, idp_sso_url, sp_entity_id, acs_url, attribute_map) SELECT id, ` + w0 + `, 'e', 'https://idp.example.test', ` + rnd + `, 'https://x.example.test/acs', '{}' FROM r`,
	"session_refresh_tokens": `INSERT INTO public.session_refresh_tokens (id, workspace_id, session_id, family_id, token_hash, expires_at) VALUES (gen_random_uuid(), ` + w0 + `, ` + pid("s1") + `, gen_random_uuid(), ` + hash + `, now())`,
	"team_closure":           cte("t", "teams", "key, name, sort_key", newKey+`, 'p', 'a'`) + `INSERT INTO public.team_closure (workspace_id, ancestor_id, descendant_id, depth) SELECT ` + w0 + `, id, id, 0 FROM t`,
	"team_key_aliases":       `INSERT INTO public.team_key_aliases (id, workspace_id, team_id, key) VALUES (gen_random_uuid(), ` + w0 + `, ` + pid("t2") + `, 'A' || upper(substr(md5(random()::text), 1, 8)))`,
	"team_members":           cte("t", "teams", "key, name, sort_key", newKey+`, 'p', 'a'`) + `INSERT INTO public.team_members (workspace_id, team_id, user_id) SELECT ` + w0 + `, id, ` + user1 + ` FROM t`,
	"teams":                  `INSERT INTO public.teams (id, workspace_id, key, name, sort_key) VALUES (gen_random_uuid(), ` + w0 + `, ` + newKey + `, 'p', 'a')`,
	"user_sessions":          `SELECT set_config('app.is_admin', '1', true); INSERT INTO public.user_sessions (id, workspace_id, user_id, realm_id, session_key) VALUES (gen_random_uuid(), ` + w0 + `, ` + user1 + `, ` + pid("realm1") + `, ` + hash + `)`,
	"view_as_sessions":       `INSERT INTO public.view_as_sessions (id, workspace_id, admin_user_id, target_kind, target_user_id, target_member_type, expires_at, jti) VALUES (gen_random_uuid(), ` + w0 + `, ` + user1 + `, 'user', ` + pid("u2") + `, 'guest', now(), ` + rnd + `)`,
	"workspace_members": `ALTER TABLE public.users NO FORCE ROW LEVEL SECURITY; SELECT set_config('app.probe_user', gen_random_uuid()::text, true); ` +
		`INSERT INTO public.users (id, kind, email, name, claimed_at) VALUES (current_setting('app.probe_user')::uuid, 'human', ` + rnd + ` || '@example.test', 'probe', now()); ` +
		`INSERT INTO public.workspace_members (id, workspace_id, user_id, member_type, role_id) VALUES (gen_random_uuid(), ` + w0 + `, current_setting('app.probe_user')::uuid, 'internal', ` + pid("r_dev") + `); ALTER TABLE public.users FORCE ROW LEVEL SECURITY`,
	"workspace_organizations": `ALTER TABLE public.organizations NO FORCE ROW LEVEL SECURITY; WITH o AS (INSERT INTO public.organizations (id, slug, name) VALUES (gen_random_uuid(), ` + rnd + `, 'p') RETURNING id) ` +
		`INSERT INTO public.workspace_organizations (workspace_id, organization_id) SELECT ` + w0 + `, id FROM o; ALTER TABLE public.organizations FORCE ROW LEVEL SECURITY`,
}

func init() {
	for n, q := range identityPlans {
		p := seedPlans["public."+n]
		p.sql = strings.TrimSpace(q)
		seedPlans["public."+n] = p
	}
}
