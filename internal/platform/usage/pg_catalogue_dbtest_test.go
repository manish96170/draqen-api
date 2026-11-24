//go:build dbtest

package usage_test

import (
	"strings"
	"testing"

	"github.com/manish96170/draqen-api/internal/platform/testkit"
	"github.com/manish96170/draqen-api/internal/platform/usage"
)

// The rule mappings and the metric allow-list are checked against the shipped migration, not against a copy.
func TestRulesAndMetricsMatchTheMigration(t *testing.T) {
	d := testkit.NewDB(t)
	var n int
	if err := d.Pool().QueryRow(bg, `SELECT count(*) FROM feature_registry`).Scan(&n); err != nil {
		t.Fatal(err)
	}
	t.Logf("feature_registry rows: %d", n)
	if n == 0 {
		t.Fatal("empty catalogue")
	}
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
