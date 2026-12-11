//go:build dbtest

package roles

import (
	"context"
	"testing"
)

// F02-48 (3.16 to 3.27): assignments, groups, keys, OAuth, access tools and shares.
func TestIdentityAssignmentKeyAndShareRules(t *testing.T) {
	e := setup(t)
	e.idFixture(t)
	su := e.conn(t, "postgres", "draqen")
	w := wsA.String()
	ra := func(role, mt, scope, sid, extra, vals string) string {
		return `INSERT INTO role_assignments (id, workspace_id, subject_type, user_id, subject_member_type, role_id, scope_type, scope_id` + extra + `) VALUES (gen_random_uuid(), '` + w + `', 'user', ` + q("u1") + `, '` + mt + `', ` + q(role) + `, '` + scope + `', ` + sid + vals + `)`
	}
	key := func(kind, owner, scopes, extra, vals string) string {
		return `INSERT INTO api_keys (id, workspace_id, owner_user_id, kind, name, prefix, key_hash, scopes, created_by_id` + extra + `) VALUES (gen_random_uuid(), '` + w + `', ` + q(owner) + `, '` + kind + `', 'k', 'p', decode(md5(random()::text), 'hex'), '` + scopes + `', ` + q("u1") + vals + `)`
	}
	runIdTries(t, su, []idTry{
		{"owner role at team scope", ra("r_owner", "internal", "team", q("t1"), "", ""), "23514"},
		{"assignment of a role of another member type", ra("r_guest", "internal", "workspace", "NULL", "", ""), "23503"},
		{"assignment at a missing team", ra("r_dev", "internal", "team", "gen_random_uuid()", "", ""), "23503"},
		{"guest clamp for an internal subject", ra("r_dev", "internal", "workspace", "NULL", ", access_level", ", 'read'"), "23514"},
		{"elevation assignment without expiry", ra("r_dev", "internal", "workspace", "NULL", ", source", ", 'elevation'"), "23514"},
		{"assignment", ra("r_dev", "internal", "workspace", "NULL", "", ""), ""},
		{"the same live assignment twice", ra("r_dev", "internal", "workspace", "NULL", "", ""), "23505"},
		{"member type of an assignment is immutable", `UPDATE role_assignments SET subject_member_type = 'guest' WHERE id = ` + q("ra1"), "23514"},
		{"group of another member type", `INSERT INTO group_members (workspace_id, group_id, user_id, member_type) VALUES ('` + w + `', ` + q("g1") + `, ` + q("u2") + `, 'guest')`, "23503"},
		{"group name is unique, case blind", `INSERT INTO groups (id, workspace_id, name) VALUES (gen_random_uuid(), '` + w + `', 'g')`, "23505"},
		{"unknown group source", `INSERT INTO groups (id, workspace_id, name, source) VALUES (gen_random_uuid(), '` + w + `', 'g2', 'ldap')`, "23514"},
		{"personal key", key("personal", "u1", "{read}", "", ""), ""},
		{"workspace key owned by a human", key("workspace", "u1", "{read}", "", ""), "23514"},
		{"workspace key owned by an app user", key("workspace", "u3", "{read,write}", "", ""), ""},
		{"scope outside read write admin", key("personal", "u1", "{root}", "", ""), "23514"},
		{"no scope", key("personal", "u1", "{}", "", ""), "23514"},
		{"explorer key without a session", key("explorer", "u1", "{read}", ", expires_at", ", now() + interval '10 minutes'"), "23514"},
		{"explorer key with a session and an expiry", key("explorer", "u1", "{read}", ", expires_at, session_id", ", now() + interval '10 minutes', "+q("s1")), ""},
		{"explorer key with the admin scope", key("explorer", "u1", "{admin}", ", expires_at, session_id", ", now() + interval '10 minutes', "+q("s1")), "23514"},
		{"key audience", key("personal", "u1", "{read}", ", audience", ", 'cli'"), "23514"},
		{"app user of a human", `INSERT INTO app_users (id, workspace_id, user_id, name, created_by_id) VALUES (gen_random_uuid(), '` + w + `', ` + q("u2") + `, 'x', ` + q("u1") + `)`, "23514"},
	})
}

// F02-48 (3.22 to 3.27): OAuth, shares and the access tools.
func TestIdentityOAuthShareAndAccessToolRules(t *testing.T) {
	e := setup(t)
	e.idFixture(t)
	su := e.conn(t, "postgres", "draqen")
	w := wsA.String()
	if _, err := su.Exec(context.Background(), `INSERT INTO customers (id, workspace_id, name, slug) VALUES ('00000000-0000-4000-8000-0000000000c1', '`+w+`', 'c', 'c-share')`); err != nil {
		t.Fatal(err)
	}
	share := func(user, cust, extra, vals string) string {
		return `INSERT INTO issue_shares (id, workspace_id, issue_id, user_id, customer_id, created_by_id` + extra + `) VALUES (gen_random_uuid(), '` + w + `', ` + q("issue1") + `, ` + user + `, ` + cust + `, ` + q("u1") + vals + `)`
	}
	runIdTries(t, su, []idTry{
		{"oauth app status", `UPDATE oauth_apps SET status = 'maybe' WHERE id = ` + q("app1"), "23514"},
		{"oauth grant actor", `UPDATE oauth_grants SET actor = 'robot' WHERE id = ` + q("gr1"), "23514"},
		{"second live grant for user, app, actor and audience", `INSERT INTO oauth_grants (id, workspace_id, oauth_app_id, actor, grantor_user_id, acting_user_id, scopes) VALUES (gen_random_uuid(), '` + w + `', ` + q("app1") + `, 'user', ` + q("u1") + `, ` + q("u1") + `, '{read}')`, "23505"},
		{"code challenge method", `UPDATE oauth_auth_codes SET code_challenge_method = 'plain' WHERE workspace_id = '` + w + `'`, "23514"},
		{"token kind", `UPDATE oauth_tokens SET kind = 'bearer' WHERE id = ` + q("tok1"), "23514"},
		{"consent request with no client", `INSERT INTO oauth_auth_requests (id, workspace_id, request_hash, params, expires_at) VALUES (gen_random_uuid(), '` + w + `', decode(md5(random()::text), 'hex'), '{}', now())`, "23514"},
		{"consent request with two clients", `INSERT INTO oauth_auth_requests (id, workspace_id, request_hash, oauth_app_id, instance_client_id, params, expires_at) VALUES (gen_random_uuid(), '` + w + `', decode(md5(random()::text), 'hex'), ` + q("app1") + `, 'dqc_cli', '{}', now())`, "23514"},
		{"share with neither grantee", share("NULL", "NULL", "", ""), "23514"},
		{"share to an internal member", share(q("u3"), "NULL", "", ""), "23514"},
		{"share with an unknown level", share(q("u2"), "NULL", ", level", ", 'own'"), "23514"},
		{"share to a customer organisation", share("NULL", "'00000000-0000-4000-8000-0000000000c1'", "", ""), ""},
		{"share to both", share(q("u2"), "gen_random_uuid()", "", ""), "23514"},
		{"the same live share twice", `INSERT INTO issue_shares (id, workspace_id, issue_id, user_id, created_by_id) VALUES (gen_random_uuid(), '` + w + `', ` + q("issue1") + `, ` + q("u2") + `, ` + q("u1") + `)`, "23505"},
		{"access request by a guest", `INSERT INTO access_requests (id, workspace_id, requester_user_id, resource_type, reason) VALUES (gen_random_uuid(), '` + w + `', ` + q("u2") + `, 'team', 'x')`, "23514"},
		{"access request twice while pending", `INSERT INTO access_requests (id, workspace_id, requester_user_id, resource_type, reason) VALUES (gen_random_uuid(), '` + w + `', ` + q("u3") + `, 'team', 'x')`, "23505"},
		{"elevation for a guest", `INSERT INTO elevations (id, workspace_id, user_id, role_id, reason, expires_at) VALUES (gen_random_uuid(), '` + w + `', ` + q("u2") + `, ` + q("r_guest") + `, 'x', now() + interval '1 hour')`, "23514"},
		{"elevation approved by the requester", `UPDATE elevations SET status = 'active', approved_by_id = ` + q("u3") + ` WHERE id = ` + q("el1"), "23514"},
		{"elevation active without an approver", `UPDATE elevations SET status = 'active' WHERE id = ` + q("el1"), "23514"},
		{"elevation approved by another user", `UPDATE elevations SET status = 'active', approved_by_id = ` + q("u1") + ` WHERE id = ` + q("el1"), ""},
		{"elevation that expires before it was requested", `UPDATE elevations SET expires_at = requested_at WHERE id = ` + q("el1"), "23514"},
		{"view as a role and a user at once", `INSERT INTO view_as_sessions (id, workspace_id, admin_user_id, target_kind, target_user_id, target_role_id, target_member_type, expires_at, jti) VALUES (gen_random_uuid(), '` + w + `', ` + q("u1") + `, 'user', ` + q("u2") + `, ` + q("r_guest") + `, 'guest', now(), 'j1')`, "23514"},
		{"view as a role", `INSERT INTO view_as_sessions (id, workspace_id, admin_user_id, target_kind, target_role_id, target_member_type, expires_at, jti) VALUES (gen_random_uuid(), '` + w + `', ` + q("u1") + `, 'role', ` + q("r_guest") + `, 'guest', now(), 'j2')`, ""},
		{"customer preview for a user target", `UPDATE view_as_sessions SET target_customer_id = gen_random_uuid() WHERE id = ` + q("va1"), "23514"},
		{"access review period reversed", `UPDATE access_reviews SET period_end = period_start - interval '1 day' WHERE id = ` + q("rev1"), "23514"},
	})
}
