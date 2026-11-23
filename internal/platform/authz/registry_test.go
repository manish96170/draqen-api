package authz_test

import "github.com/manish96170/draqen-api/internal/platform/authz"

var all3 = []string{"internal", "customer", "guest"}

func registry() authz.MapRegistry {
	in := []string{"internal"}
	a := func(i string, mt []string, scope, ent, audit string) authz.AtomInfo {
		return authz.AtomInfo{ID: i, MemberTypes: mt, APIScope: scope, Entitlement: ent, Audit: audit}
	}
	r := authz.MapRegistry{}
	for _, x := range []authz.AtomInfo{
		a("issue.read", all3, "read", "core", "none"),
		a("issue.update", []string{"internal", "customer"}, "write", "core", "none"),
		a("issue.delete", in, "write", "core", "security"),
		a("issue.transition", in, "write", "core", "none"),
		a("comment.create.external", all3, "write", "core", "none"),
		a("comment.read.internal", in, "read", "core", "none"),
		a("role.manage", in, "admin", "custom_roles", "security"),
		a("rule.manage.team", in, "write", "rules", "log"),
		a("me.drafts.manage", all3, "write", "", "none"),
		a("instance.audit.read", in, "read", "", "security"),
		a("field.<key>.view", all3, "read", "core", "none"),
		a("field.<key>.edit", all3, "write", "core", "none"),
		a("workflow.transition.<from>.<to>", in, "write", "core", "none"),
		a("authz.explain.self", in, "read", "", "none"),
		a("authz.explain.any", in, "read", "", "none"),
	} {
		r[x.ID] = x
	}
	rm := r["role.manage"]
	rm.Protected = true
	r["role.manage"] = rm
	rt := r["rule.manage.team"]
	rt.SettingGate = "rules.leads_can_manage"
	r["rule.manage.team"] = rt
	me := r["me.drafts.manage"]
	me.Baseline = true
	r["me.drafts.manage"] = me
	ia := r["instance.audit.read"]
	ia.Instance = true
	r["instance.audit.read"] = ia
	return r
}
