package entitlements_test

import (
	"context"
	"encoding/json"
	"testing"

	"github.com/manish96170/draqen-api/internal/platform/entitlements"
)

// aliases copied from data-model 06 section 24.1 (spelling -> canonical boolean key).
var aliases = map[string]string{
	"roles.custom": "custom_roles", "auth.realms": "auth_realms", "access.tools": "access_tools", "feature.customers": "customers",
	"feature.sla": "sla", "feature.email_channel": "email_channel", "feature.csat": "csat", "integration.git": "integrations_git",
	"feature.config_drafts": "draft_publish", "feature.blueprints_share": "blueprint_share", "feature.terminology": "terminology",
	"feature.custom_domain": "custom_domain", "kb.public_site": "kb_public", "kb.translations": "translation",
	"share.public_snapshot": "public_snapshot", "reports.scheduled": "scheduled_reports", "bi.read": "bi_access",
	"export.workspace": "export_full", "export.scheduled": "scheduled_reports", "config.draft_publish": "draft_publish",
	"dashboards.advanced": "dashboards_adv", "ai.byo_key": "ai_byo_key", "workspace.cross_company": "cross_company",
	"feature.email_branding": "email_branding", "feature.private_teams": "private_teams", "security.levels": "security_levels",
}

func TestAliasesResolveToCanonical(t *testing.T) {
	var fs []entitlements.Feature
	plan := map[string]json.RawMessage{}
	seen := map[string][]string{}
	for a, c := range aliases {
		seen[c] = append(seen[c], a)
	}
	for c, as := range seen {
		fs = append(fs, entitlements.Feature{Key: c, Kind: "boolean", Default: raw("false"), Aliases: as})
		plan[c] = raw("true")
	}
	e, _, _, _ := newEngine(t, func(s *entitlements.Snapshot) { s.Features, s.Plan = fs, plan })
	for a, c := range aliases {
		if !e.Has(context.Background(), ws, a) || !e.Has(context.Background(), ws, c) {
			t.Errorf("alias %q or canonical %q not granted", a, c)
		}
	}
	t.Logf("%d aliases over %d canonical keys", len(aliases), len(seen))
}

func TestAmbiguousAndChainedAliasesDeny(t *testing.T) {
	e, _, _, _ := newEngine(t, func(s *entitlements.Snapshot) {
		s.Features = []entitlements.Feature{
			{Key: "a", Kind: "boolean", Default: raw("true"), Aliases: []string{"shared", "b"}},
			{Key: "b", Kind: "boolean", Default: raw("false"), Aliases: []string{"shared", "hop"}},
		}
	})
	ctx := context.Background()
	if e.Has(ctx, ws, "shared") {
		t.Fatal("an alias claimed by two features must resolve to nothing")
	}
	if e.Has(ctx, ws, "b") {
		t.Fatal("a canonical key must win over another feature's alias of the same spelling")
	}
	if e.Has(ctx, ws, "Rules") || e.Has(ctx, ws, " a") {
		t.Fatal("lookup is exact, case and whitespace sensitive")
	}
}

func TestLayerKeysUseAliases(t *testing.T) {
	e, _, _, _ := newEngine(t, func(s *entitlements.Snapshot) {
		s.Plan = map[string]json.RawMessage{"automation": raw("true"), "ghost": raw("true")}
	})
	if !e.Has(context.Background(), ws, "rules") || e.Has(context.Background(), ws, "ghost") {
		t.Fatal("plan row under an alias must apply to the canonical key; unknown rows are ignored")
	}
}
