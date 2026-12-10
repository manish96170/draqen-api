//go:build dbtest

package security

import (
	"context"
	_ "embed"
	"strings"
)

//go:embed testdata/config_prereq.sql
var configPrereq string

// configTenant are the 23 tenant tables of the config base migrations (F03-37). Their rows need coherent parents (teams, roles, a custom field, a transition, a blueprint) and satisfy
// checks and triggers a generated INSERT cannot, so the owner step creates one complete config workspace for each suite workspace (seedPrereq) and each plan inserts one new row;
// the tables are isolated and attacked by the suite like every other tenant table, and tests/roles proves them again table by table.
var configTenant = strings.Fields(`workflow_transitions workflow_transition_acl workflow_gates team_issue_types status_visibility status_deletion_plans custom_field_defs custom_field_options
 field_configs effective_field_configs field_change_jobs field_change_backups config_references terminology workspace_languages workspace_regional custom_domains branding blueprints
 blueprint_versions workspace_blueprint_applications user_prefs ui_string_overrides`)

// configExempt are the two config tables without workspace_id: instance-level registries, SELECT only for the app role (data-model 03 3.22 and 3.27).
var configExempt = map[string]string{
	"public.languages":              "instance-level language registry, seeded by migrations, read-only for the app role (data-model 03 3.27)",
	"public.blueprint_trusted_keys": "instance-level trusted signing keys, read-only for the app role (data-model 03 3.22)",
}

var configExemptCols = map[string]string{
	"public.languages":              "catalog_version:text,code:text,completeness_pct:int2,fallback_code:text,is_enabled:bool,name_en:text,name_native:text,rtl:bool,sort_key:text",
	"public.blueprint_trusted_keys": "created_at:timestamptz,is_builtin:bool,key_id:text,label:text,public_key:text,revoked_at:timestamptz",
}

func init() {
	set := func(ws string) string {
		return "SELECT set_config('app.workspace_id', '" + ws + "', true), set_config('app.is_admin', '1', true);\n"
	}
	prereq := baseWorkspaces + noForce + "SET CONSTRAINTS ALL IMMEDIATE;\n" + identityAtoms +
		set(wsA) + strings.ReplaceAll(identityPrereq, ":WS:", wsA) + strings.ReplaceAll(configPrereq, ":WS:", wsA) +
		set(wsB) + strings.ReplaceAll(identityPrereq, ":WS:", wsB) + strings.ReplaceAll(configPrereq, ":WS:", wsB) + force
	for _, n := range configTenant {
		k := "public." + n
		seedPrereq[k] = prereq
		seedPlans[k] = plan{sql: strings.TrimSpace(configPlans[n]), owner: true, why: "foreign keys, checks and triggers need coherent parents: the rows come from the config prerequisite of the owner step (F03-37)"}
		approvals["seedPlan:"+k] = approval{secOwner, review, "", func(_ context.Context, _ env, tabs []table) error { _, err := find(tabs, k); return err }}
	}
	for name, why := range configExempt {
		exempt[name] = why
		approvals["exempt:"+name] = approval{secOwner, review, configExemptCols[name], plainRegistry(name)}
	}
	for _, t := range []string{"blueprints", "blueprint_versions", "branding"} {
		rolePins["public."+t+"|instance_rows_read"] = pin{"r", def, isNull, "", true}
	}
	rolePins["public.custom_domains|active_domain_resolve"] = pin{"r", def, `(status = 'active'::text)`, "", true}
}
