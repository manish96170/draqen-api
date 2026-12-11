//go:build dbtest

package security

import (
	"context"
	_ "embed"
	"fmt"
	"strings"
)

//go:embed testdata/identity_prereq.sql
var identityPrereq string

//go:embed testdata/identity_pins.tsv
var identityPins string

// identityAtoms: the permission atoms the identity rows need (the deployment loads them from the catalogue).
const identityAtoms = `INSERT INTO public.permission_atoms (atom, kind, pattern_regex, referent, is_baseline, is_instance, allowed_member_types, applicable_scopes, api_scope, is_protected, audit_level, since_version) VALUES
 ('role.manage', 'static', NULL, NULL, false, false, '{internal}', '{workspace,team}', 'admin', true, 'security', '1.0'),
 ('issue.read', 'static', NULL, NULL, false, false, '{internal,customer,guest}', '{workspace,team,project}', 'read', false, 'none', '1.0') ON CONFLICT DO NOTHING;
`

// identityTenant are the tenant tables of the identity base migrations (F02-48). Their rows need coherent parents (users, roles, members, realms), checks and validation
// triggers that a generated INSERT cannot satisfy, so the owner step creates one complete identity workspace for each suite workspace (seedPrereq) and the plan only
// confirms it; the tables are isolated and attacked by the suite like every other tenant table, and tests/roles proves them again table by table.
var identityTenant = strings.Fields(`access_requests access_review_items access_reviews api_key_teams api_keys app_users auth_challenges auth_realms domain_join_rules elevations group_members groups
 invitation_shares invitation_teams invitations issue_shares oauth_apps oauth_auth_codes oauth_auth_requests oauth_grants oauth_tokens organization_grants role_assignments role_permissions roles
 saml_certificates saml_realm_config session_refresh_tokens team_closure team_key_aliases team_members teams user_sessions view_as_sessions workspace_members workspace_organizations`)

// identityExempt are the identity tables without workspace_id: membership-keyed (RLS by user or workspace membership, reviewed in the policy file of the module), catalogue,
// or closed to every runtime role.
var identityExempt = map[string]string{
	"public.users":                    "global people table: RLS by membership of the context workspace or the context user, the app role updates profile columns of its own row only (data-model 01 3.2)",
	"public.workspaces":               "tenant root: RLS by the context workspace, no INSERT or DELETE for the app role, name and security policy updatable (data-model 01 3.1)",
	"public.auth_identities":          "global identity links: RLS by membership, read-only for the app role (data-model 01 3.3)",
	"public.organizations":            "instance-level companies: visible only when linked to the context workspace, read-only for the app role (data-model 01 3.11)",
	"public.permission_atoms":         "instance mirror of the permission catalogue, no tenant column, app SELECT only (data-model 01 3.15)",
	"identity.user_reference_columns": "registry of user reference columns, no tenant data, app SELECT only (data-model 01 section 11)",
	"public.local_credentials":        "password and TOTP material, RLS forced and no policy, no privilege for any runtime role (data-model 01 3.4)",
	"public.auth_signing_keys":        "token signing keys, RLS forced and no policy, no privilege for any runtime role (data-model 01 3.6.2)",
	"public.instance_admins":          "instance operators, RLS forced and no policy, no privilege for any runtime role (data-model 01 3.28)",
	"public.instance_auth_realms":     "instance login realms, RLS forced and no policy, no privilege for any runtime role (data-model 01 3.28)",
	"public.instance_sessions":        "instance sessions, RLS forced and no policy, no privilege for any runtime role (data-model 01 3.28)",
}

func identityPinOf(name string) string {
	for _, l := range strings.Split(identityPins, "\n") {
		if k, v, ok := strings.Cut(l, "\t"); ok && (k == name || "public."+k == name) {
			return v
		}
	}
	return ""
}

// membershipTable: the exemption of a table whose RLS is keyed on membership: it has no workspace_id and the app role has no INSERT or DELETE.
func membershipTable(name string) func(context.Context, env, []table) error {
	return func(_ context.Context, _ env, tabs []table) error {
		t, err := find(tabs, name)
		switch {
		case err != nil:
			return err
		case t.Tenant:
			return fmt.Errorf("%s gained a workspace_id column: isolate it instead of exempting it", name)
		case t.Ins || t.Del || t.Trunc:
			return fmt.Errorf("%s: the app role gained INSERT or DELETE", name)
		}
		return nil
	}
}

// baseWorkspaces: the suite user and the two suite workspaces, the parents of the platform tables that name a user or a workspace since F02-48 (their foreign keys).
const (
	noForce = `ALTER TABLE public.users NO FORCE ROW LEVEL SECURITY; ALTER TABLE public.workspaces NO FORCE ROW LEVEL SECURITY; ALTER TABLE public.organizations NO FORCE ROW LEVEL SECURITY;
`
	force = `ALTER TABLE public.users FORCE ROW LEVEL SECURITY; ALTER TABLE public.workspaces FORCE ROW LEVEL SECURITY; ALTER TABLE public.organizations FORCE ROW LEVEL SECURITY;
`
)

var baseWorkspaces = noForce + `INSERT INTO public.users (id, kind, email, name, claimed_at) VALUES ('00000000-0000-0000-0000-0000000000c9', 'human', 'suite@example.test', 'Suite', now()) ON CONFLICT DO NOTHING;
INSERT INTO public.workspaces (id, slug, name, mode, security_policy) VALUES ('` + wsA + `', 'suite-a', 'A', 'cross_company', '{}'), ('` + wsB + `', 'suite-b', 'B', 'cross_company', '{}') ON CONFLICT DO NOTHING;
` + force

func init() {
	gp := seedProbes["public.glossary_entries"] // the probe team needs its workspace row (foreign key since F02-48)
	gp.parent = baseWorkspaces + gp.parent
	seedProbes["public.glossary_entries"] = gp
	for _, n := range strings.Fields("config_epochs workspace_discounts seat_snapshots billing_events subscriptions retention_policies audit_verifications glossaries glossary_entries invoices voucher_redemptions rules rule_schedules rule_references rule_chain_visits rule_delays user_integration_accounts") {
		seedPrereq["public."+n] = baseWorkspaces + seedPrereq["public."+n]
	}
	seedPlans["public.voucher_redemptions"] = plan{owner: true, oneRow: true, sql: `INSERT INTO public.voucher_redemptions (id, workspace_id, voucher_id, redeemed_by_id, status) VALUES (gen_random_uuid(), nullif(current_setting('app.workspace_id', true), '')::uuid, 'ffffffff-0000-4000-8000-000000000112', '00000000-0000-0000-0000-0000000000c9', 'active')`,
		why: viaOwner + " (app SELECT only; written by billing.redeem_voucher)"}
	seedPlans["public.glossaries"] = plan{owner: true, oneRow: true, sql: `INSERT INTO public.glossaries (id, workspace_id, name) VALUES (gen_random_uuid(), nullif(current_setting('app.workspace_id', true), '')::uuid, 'probe')`,
		why: "a team glossary names a team (foreign key since F02-48): the workspace glossary is the one seeded row"}
	seedPlans["public.retention_policies"] = plan{owner: true, oneRow: true, sql: `INSERT INTO public.retention_policies (id, workspace_id, target, retention_days) VALUES (gen_random_uuid(), nullif(current_setting('app.workspace_id', true), '')::uuid, 'audit_log', 100)`,
		why: "team_id and updated_by_id name a team and a user (foreign keys since F02-48): one workspace row is seeded"}
	for _, n := range []string{"public.glossaries", "public.retention_policies"} {
		approvals["seedPlan:"+n] = approval{f00, review, "", func(_ context.Context, _ env, tabs []table) error { _, err := find(tabs, n); return err }}
	}
	seedPlans["public.audit_verifications"] = plan{owner: true, sql: `INSERT INTO public.audit_verifications (id, workspace_id, requested_by_id, status) VALUES (gen_random_uuid(), nullif(current_setting('app.workspace_id', true), '')::uuid, '00000000-0000-0000-0000-0000000000c9', 'running')`,
		why: "requested_by_id references users: a generated INSERT cannot name one, the owner step seeds the row (F02-48)"}
	approvals["seedPlan:public.audit_verifications"] = approval{f00, review, "", func(_ context.Context, _ env, tabs []table) error {
		_, err := find(tabs, "public.audit_verifications")
		return err
	}}
	approvals["seedPlan:public.voucher_redemptions"] = approval{f00, review, "", appCannotWrite("public.voucher_redemptions")}
	set := func(ws string) string {
		return "SELECT set_config('app.workspace_id', '" + ws + "', true), set_config('app.is_admin', '1', true);\n"
	}
	prereq := baseWorkspaces + noForce + "SET CONSTRAINTS ALL IMMEDIATE;\n" + identityAtoms + set(wsA) + strings.ReplaceAll(identityPrereq, ":WS:", wsA) + set(wsB) + strings.ReplaceAll(identityPrereq, ":WS:", wsB) + force
	for _, n := range identityTenant {
		k := "public." + n
		seedPrereq[k] = prereq
		seedPlans[k] = plan{sql: "SELECT 1", owner: true, why: "foreign keys, checks and validation triggers need coherent parents: the rows come from the identity prerequisite of the owner step (F02-48)"}
		approvals["seedPlan:"+k] = approval{secOwner, review, "", func(_ context.Context, _ env, tabs []table) error { _, err := find(tabs, k); return err }}
	}
	for name, why := range identityExempt {
		exempt[name] = why
		check := membershipTable(name)
		switch name {
		case "public.permission_atoms", "identity.user_reference_columns":
			check = plainRegistry(name)
		case "public.local_credentials", "public.auth_signing_keys", "public.instance_admins", "public.instance_auth_realms", "public.instance_sessions":
			check = noAppAccess(name)
		}
		approvals["exempt:"+name] = approval{secOwner, review, identityPinOf(name), check}
	}
}
