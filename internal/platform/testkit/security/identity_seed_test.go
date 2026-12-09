//go:build dbtest

package security

import (
	"context"
	"fmt"
	"strings"
)

// F02-48: the identity tables. The generic INSERTs of the suite cannot satisfy their composite parents, checks and triggers, so every tenant table gets one
// reviewed seed statement, run as the app role under the tenant context (or through the owner step where the app role has no INSERT). The parents are
// created once per workspace by seedIdentityParents (declared owner step). The global tables are exempt with their reviewed columns.

const (
	f02     = "F02"
	idW     = `nullif(current_setting('app.workspace_id', true), '')::uuid`
	idSU    = `'` + suiteUser + `'::uuid`
	idOrg1  = `'00000000-0000-0000-0000-0000000f0001'::uuid`
	idOrg2  = `'00000000-0000-0000-0000-0000000f0002'::uuid`
	idOrg3  = `'00000000-0000-0000-0000-0000000f0003'::uuid`
	idHash  = `decode(md5(random()::text), 'hex')`
	viaPlan = "the app role can write the table, but a generated INSERT cannot satisfy its composite parents, checks and triggers: the seed is one reviewed statement run as the app role"
)

// idP is the id of a parent row of the workspace in the context (the owner step creates it with the same formula).
func idP(label string) string { return `md5(` + idW + `::text || ':` + label + `')::uuid` }

var identityExempt = map[string]string{
	"users":                           "global person table: no workspace_id, RLS by membership (data-model 01 3.2); the app role reads members and edits only its own profile columns",
	"workspaces":                      "tenant root: no workspace_id, RLS by context workspace or membership (01 3.1); the app role reads and renames only",
	"auth_identities":                 "global identity links: no workspace_id, RLS by membership (01 3.3), app SELECT only",
	"organizations":                   "instance level companies: no workspace_id, RLS by link to the context workspace (01 3.11), app SELECT only",
	"local_credentials":               "global passwords: no workspace_id, no policy and no grant for any runtime role (01 3.4)",
	"permission_atoms":                "instance registry of permission atoms, no tenant column, app SELECT only (01 3.15)",
	"auth_signing_keys":               "instance signing keys, no tenant column, no app privilege (01 3.6.2)",
	"instance_auth_realms":            "instance realms, no tenant column, no app privilege (01 3.28)",
	"instance_admins":                 "instance operators, no tenant column, no app privilege (01 3.28)",
	"instance_sessions":               "instance sessions, no tenant column, no app privilege (01 3.28)",
	"oauth_instance_clients":          "first party OAuth clients, no tenant column, no app privilege (01 3.22a)",
	"identity.user_reference_columns": "registry of user reference columns, no tenant column, app SELECT only (01 11)",
}

var identityCols = map[string]string{
	"users":                           "avatar_url:text,claimed_at:timestamptz,created_at:timestamptz,email:text,email_verified_at:timestamptz,id:uuid,is_instance_admin:bool,kind:text,last_seen_at:timestamptz,merged_into_user_id:uuid,name:text,status:text,updated_at:timestamptz",
	"workspaces":                      "created_at:timestamptz,created_by_id:uuid,deleted_at:timestamptz,id:uuid,mode:text,name:text,security_policy:jsonb,slug:text,status:text,suspended_at:timestamptz,suspended_reason:text,updated_at:timestamptz,version:int4",
	"auth_identities":                 "claims:jsonb,created_at:timestamptz,email_at_provider:text,id:uuid,issuer:text,last_login_at:timestamptz,provider:text,subject:text,updated_at:timestamptz,user_id:uuid",
	"local_credentials":               "created_at:timestamptz,failed_attempts:int4,locked_until:timestamptz,password_hash:text,password_updated_at:timestamptz,recovery_codes_hash:_text,totp_enabled_at:timestamptz,totp_last_step:int8,totp_secret_enc:bytea,updated_at:timestamptz,user_id:uuid",
	"permission_atoms":                "allowed_member_types:_text,api_scope:text,applicable_scopes:_text,atom:text,audit_level:text,deprecated_at:timestamptz,entitlement_key:text,is_baseline:bool,is_instance:bool,is_protected:bool,kind:text,pattern_regex:text,referent:text,since_version:text",
	"organizations":                   "created_at:timestamptz,id:uuid,name:text,slug:text,status:text,updated_at:timestamptz",
	"instance_auth_realms":            "allowed_email_domains:_text,audience:text,config:jsonb,created_at:timestamptz,id:uuid,is_enabled:bool,issuer:text,name:text,provider:text,require_email_verified:bool,secret_enc:bytea,updated_at:timestamptz",
	"auth_signing_keys":               "alg:text,created_at:timestamptz,kid:text,not_before:timestamptz,private_key_enc:bytea,public_jwk:jsonb,retire_after:timestamptz,status:text",
	"oauth_instance_clients":          "client_id:text,created_at:timestamptz,is_public_client:bool,name:text,redirect_uris:_text,scopes:_text,status:text,updated_at:timestamptz",
	"instance_admins":                 "bootstrap_secret_ref:text,created_at:timestamptz,credential_rotated_at:timestamptz,granted_at:timestamptz,granted_by_id:uuid,is_bootstrap:bool,mfa_enrolled_at:timestamptz,mfa_required:bool,must_rotate_credential:bool,revoked_at:timestamptz,updated_at:timestamptz,user_id:uuid",
	"instance_sessions":               "absolute_expires_at:timestamptz,auth_time:timestamptz,created_at:timestamptz,expires_at:timestamptz,id:uuid,ip:inet,realm_id:uuid,revoked_at:timestamptz,session_key:bytea,user_agent:text,user_id:uuid",
	"identity.user_reference_columns": "column_name:text,conflict:text,domain:text,hook:text,kind:text,polymorphic_type_column:text,polymorphic_type_value:text,table_name:text",
}

// globalRLS: a global identity table keeps its row level security and gains no workspace_id (the membership policies are tested by tests/roles).
func globalRLS(name string) func(context.Context, env, []table) error {
	return func(_ context.Context, _ env, tabs []table) error {
		t, err := find(tabs, name)
		switch {
		case err != nil:
			return err
		case t.Tenant:
			return fmt.Errorf("%s gained a workspace_id column: isolate it instead of exempting it", name)
		case !t.RLS:
			return fmt.Errorf("%s lost row level security", name)
		}
		return nil
	}
}

func init() {
	for k, p := range identityPlans {
		if !strings.Contains(k, ".") {
			delete(identityPlans, k)
			k = "public." + k
		}
		p.why = viaPlan
		if p.owner {
			p.why = viaOwner + " (written through definer functions of F01 and F02)"
		}
		seedPlans[k] = p
		check := appCannotWrite(k)
		if !p.owner {
			check = func(_ context.Context, _ env, tabs []table) error {
				t, err := find(tabs, k)
				if err == nil && !t.Ins {
					err = fmt.Errorf("%s: the app role cannot INSERT any more: remove the seed plan entry", k)
				}
				return err
			}
		}
		approvals["seedPlan:"+k] = approval{f02, review, "", check}
	}
	for n, why := range identityExempt {
		key := n
		if !strings.Contains(n, ".") {
			key = "public." + n
		}
		exempt[key] = why
		removal := plainRegistry(key)
		switch n {
		case "users", "workspaces", "auth_identities", "organizations":
			removal = globalRLS(key)
		case "local_credentials", "auth_signing_keys", "instance_auth_realms", "instance_admins", "instance_sessions", "oauth_instance_clients":
			removal = noAppAccess(key)
		}
		approvals["exempt:"+key] = approval{f02, review, identityCols[n], removal}
	}
}

// seedIdentityParents creates what the seed statements above refer to: the workspaces (cross company mode), the shared users, the atom and the
// organisations, then per workspace the roles, members, team, realms, session, app, grant, group, invitation and key. Idempotent.
func seedIdentityParents(e env) error {
	if e.owner == nil {
		return nil
	}
	var b strings.Builder
	g := func(table, sql string) {
		fmt.Fprintf(&b, "ALTER TABLE public.%s NO FORCE ROW LEVEL SECURITY; %s; ALTER TABLE public.%s FORCE ROW LEVEL SECURITY; ", table, sql, table)
	}
	g("workspaces", fmt.Sprintf(`INSERT INTO public.workspaces (id, slug, name, mode) VALUES ('%s', 'sec-a', 'A', 'cross_company'), ('%s', 'sec-b', 'B', 'cross_company') ON CONFLICT DO NOTHING`, wsA, wsB))
	g("organizations", `INSERT INTO public.organizations (id, slug, name) VALUES (`+idOrg1+`, 'sec-o1', 'O1'), (`+idOrg2+`, 'sec-o2', 'O2'), (`+idOrg3+`, 'sec-o3', 'O3') ON CONFLICT DO NOTHING`)
	g("users", `INSERT INTO public.users (id, email, name, claimed_at) VALUES (`+idSU+`, 'sec-su@example.test', 'Suite', now()) ON CONFLICT DO NOTHING`)
	b.WriteString(`INSERT INTO public.permission_atoms (atom, allowed_member_types, applicable_scopes, since_version) VALUES ('sec.probe.read', '{internal,customer,guest}', '{workspace,team}', '1') ON CONFLICT DO NOTHING; `)
	if err := e.owner(b.String()); err != nil {
		return err
	}
	for _, ws := range []string{wsA, wsB} {
		p := func(l string) string { return fmt.Sprintf("md5('%s:%s')::uuid", ws, l) }
		var s strings.Builder
		s.WriteString(`ALTER TABLE public.users NO FORCE ROW LEVEL SECURITY; `)
		fmt.Fprintf(&s, `INSERT INTO public.users (id, email, name, claimed_at, kind) VALUES (%s, 'u2-%s@example.test', 'U2', now(), 'human'), (%s, 'u3-%s@example.test', 'U3', now(), 'human'), (%s, NULL, 'App', now(), 'app') ON CONFLICT DO NOTHING; `,
			p("u2"), ws[:8], p("u3"), ws[:8], p("uapp"))
		s.WriteString(`ALTER TABLE public.users FORCE ROW LEVEL SECURITY; `)
		stmts := []string{
			fmt.Sprintf(`INSERT INTO public.roles (id, workspace_id, name, member_type, sort_key) VALUES (%s, '%s', 'sec-dev', 'internal', 'a'), (%s, '%s', 'sec-cus', 'customer', 'b')`, p("rdev"), ws, p("rcus"), ws),
			fmt.Sprintf(`INSERT INTO public.workspace_members (id, workspace_id, user_id, member_type, role_id) VALUES (gen_random_uuid(), '%s', %s, 'internal', %s), (gen_random_uuid(), '%s', %s, 'customer', %s), (gen_random_uuid(), '%s', %s, 'internal', %s)`,
				ws, idSU, p("rdev"), ws, p("u2"), p("rcus"), ws, p("uapp"), p("rdev")),
			fmt.Sprintf(`INSERT INTO public.workspace_organizations (workspace_id, organization_id) VALUES ('%s', %s), ('%s', %s)`, ws, idOrg1, ws, idOrg2),
			fmt.Sprintf(`INSERT INTO public.teams (id, workspace_id, key, name, sort_key) VALUES (%s, '%s', 'SEC', 'T', 'a')`, p("t1"), ws),
			fmt.Sprintf(`INSERT INTO public.teams (id, workspace_id, key, name, sort_key) SELECT md5('%s:team' || g)::uuid, '%s', 'SX' || g, 'T', 'b' FROM generate_series(0, 10) g`, ws, ws),
			fmt.Sprintf(`INSERT INTO public.auth_realms (id, workspace_id, name, member_type, provider) VALUES (%s, '%s', 'sec-local', 'internal', 'local')`, p("rl"), ws),
			fmt.Sprintf(`INSERT INTO public.auth_realms (id, workspace_id, name, member_type, provider, issuer, audience) VALUES (%s, '%s', 'sec-saml', 'internal', 'saml', 'sec-issuer', 'sec-aud')`, p("rlsaml"), ws),
			fmt.Sprintf(`INSERT INTO public.user_sessions (id, workspace_id, user_id, session_key) VALUES (%s, '%s', %s, decode(md5('%s:s1'), 'hex'))`, p("s1"), ws, idSU, ws),
			fmt.Sprintf(`INSERT INTO public.oauth_apps (id, workspace_id, client_id, name, redirect_uris, created_by_id) VALUES (%s, '%s', 'sec-%s', 'App', '{https://example.test/cb}', %s)`, p("oa"), ws, ws, idSU),
			fmt.Sprintf(`INSERT INTO public.oauth_grants (id, workspace_id, oauth_app_id, actor, grantor_user_id, acting_user_id, scopes) VALUES (%s, '%s', %s, 'user', %s, %s, '{read}')`, p("g1"), ws, p("oa"), idSU, idSU),
			fmt.Sprintf(`INSERT INTO public.groups (id, workspace_id, name) VALUES (%s, '%s', 'sec-group')`, p("grp"), ws),
			fmt.Sprintf(`INSERT INTO public.invitations (id, workspace_id, email, member_type, role_id, token_hash, invited_by_id) VALUES (%s, '%s', 'iv@example.test', 'internal', %s, decode(md5('%s:iv'), 'hex'), %s)`, p("iv"), ws, p("rdev"), ws, idSU),
			fmt.Sprintf(`INSERT INTO public.api_keys (id, workspace_id, owner_user_id, name, prefix, key_hash, created_by_id) VALUES (%s, '%s', %s, 'k', 'p', decode(md5('%s:key'), 'hex'), %s)`, p("key1"), ws, idSU, ws, idSU),
		}
		s.WriteString(`SELECT set_config('app.user_id', '` + suiteUser + `', true); ` + strings.Join(stmts, " ON CONFLICT DO NOTHING; ") + " ON CONFLICT DO NOTHING;")
		if err := ownerAs(e, ws, s.String()); err != nil {
			return fmt.Errorf("identity parents of %s: %w", ws[:2], err)
		}
	}
	return nil
}
