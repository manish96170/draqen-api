//go:build dbtest

package usage_test

import (
	"os"
	"path/filepath"
	"slices"
	"strings"
	"testing"

	"gopkg.in/yaml.v3"

	"github.com/manish96170/draqen-api/internal/platform/testkit"
	"github.com/manish96170/draqen-api/internal/platform/usage"
)

// catalogueKeys reads the entitlement_keys of the committed permission catalogue snapshot (the 95 keys of F00 24.1).
func catalogueKeys(t *testing.T) map[string]bool {
	t.Helper()
	b, err := os.ReadFile(filepath.Join("..", "..", "..", "catalogs-snapshot", "permissions.merged.yaml"))
	if err != nil {
		t.Fatal(err)
	}
	var doc struct {
		Keys []struct {
			Key string `yaml:"key"`
		} `yaml:"entitlement_keys"`
	}
	if err := yaml.Unmarshal(b, &doc); err != nil {
		t.Fatal(err)
	}
	out := map[string]bool{}
	for _, k := range doc.Keys {
		out[k.Key] = true
	}
	return out
}

// registryOnly are the seeded registry keys the permission catalogue does not list: the numeric limits and quotas of 06 section 25 and the
// features modelled separately later. docs.collab, sla.policies.max and sla.calendars.max are in both since the docs catalogue sync of Dec 10 2026 (docs #97), so they left this list. The catalogue lists 99 keys, the registry seeds 120:
// both are right for what they are, and this test pins the difference so a rename, deletion or unreviewed addition on either side fails.
var registryOnly = []string{"ai.tokens_per_month", "api.rate_multiplier", "api_keys.max_per_user", "audit.retention_days", "custom_fields.max",
	"customers.max", "email.addresses.max", "email.custom_domains.max", "export.max_bytes", "groups.max", "integrations.max_count",
	"members.max", "oauth_apps.max", "rules.actions_per_rule", "rules.limits_raisable", "rules.max_delay_days", "rules.per_workspace",
	"rules.runs_per_month", "statuses.per_workflow.max", "storage.bytes", "translation.chars_per_month",
	"webhooks.max_count", "workflows.max"}

// instance_admin is an instance role (06 section 25), not a plan feature, so it is the one catalogue key without a registry row.
//
// view_insights (Plus, catalogue addendum M01) is catalogue-only until a platform seed adds its registry row: TODO owner of F00/F21 to seed it.
var catalogueOnly = []string{"instance_admin", "view_insights"}

func TestRegistryAndCatalogueAgreeExceptTheReviewedDifference(t *testing.T) {
	d := testkit.NewDB(t)
	rows, err := d.Pool().Query(bg, `SELECT key, aliases FROM feature_registry`)
	if err != nil {
		t.Fatal(err)
	}
	defer rows.Close()
	reg, byAlias := map[string]bool{}, map[string]bool{}
	for rows.Next() {
		var k string
		var al []string
		if err := rows.Scan(&k, &al); err != nil {
			t.Fatal(err)
		}
		reg[k] = true
		for _, a := range al {
			byAlias[a] = true
		}
	}
	cat := catalogueKeys(t)
	if len(cat) != 99 || len(reg) != 120 {
		t.Fatalf("catalogue lists %d keys (want 99), registry seeds %d (want 120)", len(cat), len(reg))
	}
	var missing, extra []string
	for k := range cat {
		if !reg[k] && !byAlias[k] && !slices.Contains(catalogueOnly, k) {
			missing = append(missing, k)
		}
	}
	for k := range reg {
		if !cat[k] {
			extra = append(extra, k)
		}
	}
	slices.Sort(extra)
	t.Logf("registry-only keys (%d): %v", len(extra), extra)
	if len(missing) != 0 {
		t.Fatalf("catalogue keys with no registry row or alias: %v", missing)
	}
	if !slices.Equal(extra, registryOnly) {
		t.Fatalf("registry-only keys changed (review them, then update the list): %v", extra)
	}
}

// ruleMap is the reviewed resource to key to metrics map of 06 24.5 (the limit events of 13.7). api_requests (a rate), exports (a per-file
// size) and webhooks (a count) have events in the catalogue enum but no monthly limit, so they are deliberately not rules here.
var ruleMap = map[string]struct {
	key     string
	metrics []string
}{
	"rule_runs": {"rules.runs_per_month", []string{"rule_evaluations"}}, "translation_chars": {"translation.chars_per_month", []string{"translation_chars"}},
	"ai_tokens": {"ai.tokens_per_month", []string{"ai_tokens_in", "ai_tokens_out"}}, "storage_bytes": {"storage.bytes", []string{"storage_bytes"}},
	"seats": {"members.max", []string{"seats_active"}}, "issues": {"issues.max", []string{"issues_active"}}, "teams": {"teams.max", []string{"teams_active"}},
}

func TestDefaultRulesAreTheReviewedMap(t *testing.T) {
	if len(usage.DefaultRules) != len(ruleMap) {
		t.Fatalf("%d rules, reviewed map has %d", len(usage.DefaultRules), len(ruleMap))
	}
	for _, r := range usage.DefaultRules {
		w, ok := ruleMap[r.Resource]
		if !ok || w.key != r.Key || !slices.Equal(w.metrics, r.Metrics) || r.Dimension != "" {
			t.Fatalf("rule %+v differs from the reviewed map %+v", r, w)
		}
	}
}

// The rule mappings and the metric allow-list are checked against the shipped migration, not against a copy.
func TestRulesAndMetricsMatchTheMigration(t *testing.T) {
	d := testkit.NewDB(t)
	for _, r := range usage.DefaultRules {
		var kind string
		if err := d.Pool().QueryRow(bg, `SELECT kind FROM feature_registry WHERE key = $1`, r.Key).Scan(&kind); err != nil {
			t.Fatalf("rule %s: entitlement key %s is not in feature_registry: %v", r.Resource, r.Key, err)
		}
		if kind != "limit" && kind != "quota" {
			t.Fatalf("rule %s: key %s is a %s, a limit check needs limit or quota", r.Resource, r.Key, kind)
		}
	}
	var def string
	if err := d.Pool().QueryRow(bg, `SELECT pg_get_constraintdef(oid) FROM pg_constraint WHERE conrelid = 'usage_counters'::regclass AND contype = 'c'
		AND pg_get_constraintdef(oid) LIKE '%metric%'`).Scan(&def); err != nil {
		t.Fatal(err)
	}
	if got := strings.Count(def, "'") / 2; got != len(usage.MetricKinds()) {
		t.Fatalf("migration allows %d metrics, the meter %d", got, len(usage.MetricKinds()))
	}
	for m := range usage.MetricKinds() {
		if !strings.Contains(def, "'"+m+"'") {
			t.Fatalf("metric %s is accepted by the meter but not by usage_counters", m)
		}
	}
}
