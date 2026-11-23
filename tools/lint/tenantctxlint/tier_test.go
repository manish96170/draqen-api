package main

import "testing"

func TestTierIsTheDeploymentTier(t *testing.T) {
	extra := map[string]string{"internal/platform/tenancy/t.go": "package tenancy\n\ntype Tier string\n\nconst TierSilo Tier = \"silo\"\n\ntype Placement struct{ Tier Tier }\n"}
	runWith(t, extra, []tcase{
		{"M02 an admin role tier is not a deployment tier", "package svc\n\ntype Principal struct{ Tier string }\n\nfunc IsAdmin(p Principal) bool { return p.Tier == \"superadmin\" }\n", nil},
		{"M02 a Placement tier compared through an alias", "package svc\n\ntype Placement struct{ Tier string }\n\nfunc route(p Placement) bool {\n\tmode := p.Tier\n\treturn mode == \"silo\"\n}\n", []string{"7:tier-branch"}},
		{"M02 the tenancy tier type", "package svc\n\nimport \"" + mod + "/internal/platform/tenancy\"\n\nfunc f(t tenancy.Tier) bool { return t == tenancy.TierSilo }\n", []string{"5:tier-branch"}},
		{"M02 a switch on the tenancy tier", "package svc\n\nimport \"" + mod + "/internal/platform/tenancy\"\n\nfunc f(t tenancy.Tier) int {\n\tswitch t {\n\t}\n\treturn 0\n}\n", []string{"6:tier-branch"}},
		{"M02 a variable named tier that is not one", "package svc\n\nfunc f(tier int) bool { return tier == 1 }\n", nil},
	})
}
