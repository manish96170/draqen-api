//go:build dbtest

package roles

import "testing"

// F02-48 (3.5.2, 3.11, 3.28, P1): SAML configuration, certificates, organisations and the instance tables.
func TestIdentitySamlOrgAndInstanceRules(t *testing.T) {
	e := setup(t)
	e.idFixture(t)
	su := e.conn(t, "postgres", "draqen")
	w := wsA.String()
	cert := func(use, status, key, fp string) string {
		return `INSERT INTO saml_certificates (id, workspace_id, realm_id, use, status, cert_pem, fingerprint_sha256, not_before, not_after, private_key_enc) VALUES (gen_random_uuid(), '` + w + `', ` + q("realm2") + `, '` + use + `', '` + status + `', 'p', '` + fp + `', now(), now(), ` + key + `)`
	}
	grant := func(grantor, grantee, scope, sid, extra, vals string) string {
		return `INSERT INTO organization_grants (id, workspace_id, grantor_org_id, grantee_org_id, scope_type, scope_id, granted_by_id` + extra + `) VALUES (gen_random_uuid(), '` + w + `', ` + q(grantor) + `, ` + q(grantee) + `, '` + scope + `', ` + sid + `, ` + q("u1") + vals + `)`
	}
	adm := `INSERT INTO instance_admins (user_id) VALUES (`
	runIdTries(t, su, []idTry{
		{"saml config of a local realm", `INSERT INTO saml_realm_config (realm_id, workspace_id, idp_entity_id, idp_sso_url, sp_entity_id, acs_url, attribute_map) VALUES (` + q("realm1") + `, '` + w + `', 'e', 'u', 'sp-x', 'a', '{}')`, "23514"},
		{"unsigned assertions are never accepted", `UPDATE saml_realm_config SET want_assertions_signed = false WHERE workspace_id = '` + w + `'`, "23514"},
		{"clock skew bounds", `UPDATE saml_realm_config SET clock_skew_s = 301 WHERE workspace_id = '` + w + `'`, "23514"},
		{"binding", `UPDATE saml_realm_config SET idp_sso_binding = 'soap' WHERE workspace_id = '` + w + `'`, "23514"},
		{"service provider entity id is unique", `UPDATE saml_realm_config SET sp_entity_id = (SELECT sp_entity_id FROM saml_realm_config WHERE workspace_id = '` + wsB.String() + `') WHERE workspace_id = '` + w + `'`, "23505"},
		{"idp certificate with a private key", cert("idp", "active", "'\\x00'::bytea", "f1"), "23514"},
		{"service provider certificate without a key", cert("sp_signing", "active", "NULL", "f2"), "23514"},
		{"service provider certificate", cert("sp_signing", "active", "'\\x00'::bytea", "f3"), ""},
		{"second active signing certificate", cert("sp_signing", "active", "'\\x00'::bytea", "f4"), "23505"},
		{"retiring and retired certificates", cert("sp_signing", "retiring", "'\\x00'::bytea", "f5") + `; ` + cert("sp_signing", "retired", "NULL", "f6"), ""},
		{"several idp certificates may be active", cert("idp", "active", "NULL", "f7"), ""},
		{"the same fingerprint twice", cert("idp", "active", "NULL", "f7"), "23505"},
		{"grant to the own organisation", grant("o1", "o1", "team", q("t1"), "", ""), "23514"},
		{"grant of an unknown scope type", grant("o1", "o2", "label", q("t1"), "", ""), "23514"},
		{"team grant of a team of another organisation", grant("o2", "o1", "team", q("t1"), "", ""), "23514"},
		{"issue grant", grant("o1", "o2", "issue", "gen_random_uuid()", "", ""), ""},
		{"grant that lasts more than a year", grant("o1", "o2", "issue", "gen_random_uuid()", ", expires_at", ", now() + interval '400 days'"), "23514"},
		{"grant level", grant("o1", "o2", "issue", "gen_random_uuid()", ", level", ", 'edit'"), "23514"},
		{"no organisation links in a single company workspace", `INSERT INTO workspaces (id, slug, name, security_policy) VALUES ('00000000-0000-0000-0000-0000000000b1', 'single', 's', '{}'); INSERT INTO workspace_organizations (workspace_id, organization_id) VALUES ('00000000-0000-0000-0000-0000000000b1', ` + q("o1") + `)`, "23514"},
		{"no organisation team in a single company workspace", `INSERT INTO teams (id, workspace_id, key, name, sort_key, organization_id) VALUES (gen_random_uuid(), '00000000-0000-0000-0000-0000000000b1', 'ORG', 'o', 'a', ` + q("o1") + `)`, "23514"},
		{"the first instance admin", adm + q("u1") + `)`, ""},
		{"the mirror column follows", `SELECT 1/(SELECT count(*)::int FROM users WHERE id = ` + q("u1") + ` AND is_instance_admin)`, ""},
		{"a second instance admin", adm + q("u2") + `)`, ""},
		{"revoke one", `UPDATE instance_admins SET revoked_at = now() WHERE user_id = ` + q("u2"), ""},
		{"the mirror drops", `SELECT 1/(SELECT count(*)::int FROM users WHERE id = ` + q("u2") + ` AND NOT is_instance_admin)`, ""},
		{"revoke the last active instance admin", `UPDATE instance_admins SET revoked_at = now() WHERE user_id = ` + q("u1"), "23514"},
		{"remove the last active instance admin", `DELETE FROM instance_admins WHERE user_id = ` + q("u1"), "23514"},
		{"instance realm", `INSERT INTO instance_auth_realms (id, name, provider, issuer, audience) VALUES ('00000000-0000-0000-0000-0000000000a1', 'inst', 'oidc', 'https://i.example.test', 'x')`, ""},
		{"instance realm provider", `INSERT INTO instance_auth_realms (id, name, provider, issuer, audience) VALUES (gen_random_uuid(), 'bad', 'local', 'x', 'x')`, "23514"},
		{"instance session of a revoked admin", `INSERT INTO instance_sessions (id, user_id, realm_id, session_key, auth_time, expires_at, absolute_expires_at) VALUES (gen_random_uuid(), ` + q("u2") + `, '00000000-0000-0000-0000-0000000000a1', decode(md5('i1'), 'hex'), now(), now() + interval '1 hour', now() + interval '2 hours')`, "23514"},
		{"instance session longer than 8 hours", `INSERT INTO instance_sessions (id, user_id, realm_id, session_key, auth_time, expires_at, absolute_expires_at) VALUES (gen_random_uuid(), ` + q("u1") + `, '00000000-0000-0000-0000-0000000000a1', decode(md5('i2'), 'hex'), now(), now() + interval '9 hours', now() + interval '10 hours')`, "23514"},
		{"instance session", `INSERT INTO instance_sessions (id, user_id, realm_id, session_key, auth_time, expires_at, absolute_expires_at) VALUES (gen_random_uuid(), ` + q("u1") + `, '00000000-0000-0000-0000-0000000000a1', decode(md5('i3'), 'hex'), now(), now() + interval '8 hours', now() + interval '24 hours')`, ""},
	})
}
