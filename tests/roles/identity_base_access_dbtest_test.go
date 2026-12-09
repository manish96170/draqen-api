//go:build dbtest

package roles

import "testing"

// F02-48 (3.5 to 3.8, 3.10): realms, challenges, sessions, domain rules and invitations.
func TestIdentityAuthTableRules(t *testing.T) {
	e := setup(t)
	e.idFixture(t)
	su := e.conn(t, "postgres", "draqen")
	w := wsA.String()
	realm := func(name, prov, iss, aud, extra string) string {
		cols, vals := "", ""
		if extra != "" {
			cols, vals = ", is_default", ", "+extra
		}
		return `INSERT INTO auth_realms (id, workspace_id, name, member_type, provider, issuer, audience` + cols + `) VALUES (gen_random_uuid(), '` + w + `', '` + name + `', 'internal', '` + prov + `', ` + iss + `, ` + aud + vals + `)`
	}
	rule := func(dom, mt, extra, vals string) string {
		return `INSERT INTO domain_join_rules (id, workspace_id, domain, member_type, role_id` + extra + `) VALUES (gen_random_uuid(), '` + w + `', '` + dom + `', '` + mt + `', ` + q("r_dev") + vals + `)`
	}
	inv := func(email, mt, role, extra, vals string) string {
		return `INSERT INTO invitations (id, workspace_id, email, member_type, role_id, token_hash, invited_by_id` + extra + `) VALUES (gen_random_uuid(), '` + w + `', '` + email + `', '` + mt + `', ` + q(role) + `, decode(md5(random()::text), 'hex'), ` + q("u1") + vals + `)`
	}
	runIdTries(t, su, []idTry{
		{"oidc realm needs issuer and audience", realm("R1", "oidc", "NULL", "NULL", ""), "23514"},
		{"oidc realm", realm("R1", "oidc", "'https://i.example.test'", "'aud'", ""), ""},
		{"realm name is unique per workspace, case blind", realm("r1", "local", "NULL", "NULL", ""), "23505"},
		{"same issuer and audience twice", realm("R2", "oidc", "'https://i.example.test'", "'aud'", ""), "23505"},
		{"a default realm", realm("R3", "local", "NULL", "NULL", "true"), ""},
		{"one default realm per member type", realm("R5", "local", "NULL", "NULL", "true"), "23505"},
		{"unknown realm provider", realm("R4", "bogus", "NULL", "NULL", ""), "23514"},
		{"challenge needs a realm of the workspace pair", `INSERT INTO auth_challenges (id, workspace_id, email, purpose, code_hash, expires_at) VALUES (gen_random_uuid(), '` + w + `', 'a@example.test', 'magic_link', decode(md5(random()::text), 'hex'), now())`, "23514"},
		{"challenge without email for a magic link", `INSERT INTO auth_challenges (id, workspace_id, realm_id, purpose, code_hash, expires_at) VALUES (gen_random_uuid(), '` + w + `', ` + q("realm1") + `, 'magic_link', decode(md5(random()::text), 'hex'), now())`, "23514"},
		{"challenge of an instance realm needs no workspace", `INSERT INTO instance_auth_realms (id, name, provider, issuer, audience) VALUES ('00000000-0000-0000-0000-0000000000a1', 'inst', 'oidc', 'https://i.example.test', 'x')`, ""},
		{"instance challenge", `INSERT INTO auth_challenges (id, instance_realm_id, email, purpose, code_hash, expires_at) VALUES (gen_random_uuid(), '00000000-0000-0000-0000-0000000000a1', 'a@example.test', 'email_otp', decode(md5(random()::text), 'hex'), now())`, ""},
		{"instance challenge with a workspace", `INSERT INTO auth_challenges (id, workspace_id, instance_realm_id, email, purpose, code_hash, expires_at) VALUES (gen_random_uuid(), '` + w + `', '00000000-0000-0000-0000-0000000000a1', 'a@example.test', 'email_otp', decode(md5(random()::text), 'hex'), now())`, "23514"},
		{"deleting the realm of a session keeps the session", `DELETE FROM auth_challenges WHERE realm_id = ` + q("realm1") + `; DELETE FROM auth_realms WHERE id = ` + q("realm1") + `; SELECT 1/(SELECT count(*)::int FROM user_sessions WHERE id = ` + q("s1") + ` AND realm_id IS NULL)`, ""},
		{"session client", `UPDATE user_sessions SET client = 'toaster' WHERE id = ` + q("s1"), "23514"},
		{"domain rule: customer rule needs a customer", rule("a.example.test", "customer", "", ""), "23514"},
		{"domain rule: guests have none", rule("b.example.test", "guest", "", ""), "23514"},
		{"domain rule: auto join needs a verified domain", rule("c.example.test", "internal", ", mode", ", 'auto_join'"), "23514"},
		{"domain rule: internal match only", rule("d.example.test", "internal", ", mode", ", 'match_only'"), "23514"},
		{"domain rule: upper case domain", rule("E.example.test", "internal", "", ""), "23514"},
		{"domain rule", rule("f.example.test", "internal", "", ""), ""},
		{"domain rule twice", rule("f.example.test", "internal", "", ""), "23505"},
		{"customer invitation needs a customer", inv("c@example.test", "customer", "r_dev", "", ""), "23514"},
		{"guest invitation needs an expiry", inv("g@example.test", "guest", "r_guest", "", ""), "23514"},
		{"one pending invitation per email", inv("new@example.test", "internal", "r_dev", "", ""), "23505"},
		{"invitation role of another member type", inv("x@example.test", "internal", "r_guest", "", ""), "23503"},
		{"invitation teams of customers and guests are refused", `INSERT INTO invitations (id, workspace_id, email, member_type, role_id, token_hash, invited_by_id, member_expires_at) VALUES (` + q("inv2") + `, '` + w + `', 'g2@example.test', 'guest', ` + q("r_guest") + `, decode(md5('t2'), 'hex'), ` + q("u1") + `, now() + interval '1 day'); INSERT INTO invitation_teams (workspace_id, invitation_id, team_id) VALUES ('` + w + `', ` + q("inv2") + `, ` + q("t2") + `)`, "23514"},
		{"invitation team of a missing team", `INSERT INTO invitation_teams (workspace_id, invitation_id, team_id) VALUES ('` + w + `', ` + q("inv1") + `, gen_random_uuid())`, "23503"},
	})
}
