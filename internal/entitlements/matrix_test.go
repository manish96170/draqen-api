package entitlements_test

import (
	"encoding/json"
	"os"
	"regexp"
	"strings"
	"testing"

	"github.com/manish96170/draqen-api/internal/entitlements"
	pe "github.com/manish96170/draqen-api/internal/platform/entitlements"
)

const seedFile = "../../db/migrations/platform/20260101000310_platform_seeds.sql"

// Counts of the seed as of this unit: a change to the seed must update the fixture on purpose.
const seedRegistryRows = 120

var (
	planOrder = []string{"free", "pro", "plus", "enterprise", "internal"}
	rowStart  = regexp.MustCompile(`(?m)^\s+\('`)
	featRow   = regexp.MustCompile(`(?m)^\s+\('([^']+)', '(boolean|limit|enum|quota)', (?:NULL|'[^']*'), '(?:[^']|'')*', '((?:[^']|'')*)',`)
	planRow   = regexp.MustCompile(`(?m)^\s+\('(free|pro|plus|enterprise|internal)', '([^']+)', '(.*)'\)`)
)

// seedSection returns the VALUES block of one INSERT of the seed, from the marker to its ON CONFLICT.
func seedSection(t *testing.T, marker string) string {
	t.Helper()
	b, err := os.ReadFile(seedFile)
	if err != nil {
		t.Fatalf("read seed: %v", err)
	}
	s := string(b)
	i := strings.Index(s, marker)
	if i < 0 {
		t.Fatalf("seed marker %q not found", marker)
	}
	j := strings.Index(s[i:], "ON CONFLICT")
	if j < 0 {
		t.Fatalf("seed section %q has no ON CONFLICT", marker)
	}
	return s[i : i+j]
}

// seedMatrix is parsed from the plan_entitlements rows of the platform seed, so the fixture cannot drift from the real matrix.
// Licensable holds docs.collab (platform 20261215020200) and the keys the unit tests use to exercise the licence layer.
func seedMatrix(t *testing.T) entitlements.Matrix {
	t.Helper()
	m := entitlements.Matrix{
		Plans: []entitlements.Plan{
			{Key: "internal", Rank: 5}, {Key: "enterprise", Rank: 4, Public: true}, {Key: "free", Rank: 1, Public: true},
			{Key: "plus", Rank: 3, Public: true}, {Key: "pro", Rank: 2, Public: true},
		},
		Values:     map[string]map[string]json.RawMessage{},
		Licensable: map[string]bool{"docs.collab": true, "rules": true, "sla": true, "teams.max": true},
	}
	for _, p := range planOrder {
		m.Values[p] = map[string]json.RawMessage{}
	}
	sec := seedSection(t, "INSERT INTO plan_entitlements")
	rows := planRow.FindAllStringSubmatch(sec, -1)
	if want := len(rowStart.FindAllString(sec, -1)); len(rows) != want || want != seedRegistryRows*len(planOrder) {
		t.Fatalf("plan rows parsed %d, VALUES rows %d, want %d", len(rows), want, seedRegistryRows*len(planOrder))
	}
	for _, r := range rows {
		m.Values[r[1]][r[2]] = json.RawMessage(r[3])
	}
	for _, p := range planOrder {
		if len(m.Values[p]) != seedRegistryRows {
			t.Fatalf("plan %s has %d rows, want %d", p, len(m.Values[p]), seedRegistryRows)
		}
	}
	return m
}

// seedFeatures is the feature_registry seed: key, kind and default value of every row.
func seedFeatures(t *testing.T) []pe.Feature {
	t.Helper()
	sec := seedSection(t, "INSERT INTO feature_registry")
	rows := featRow.FindAllStringSubmatch(sec, -1)
	if want := len(rowStart.FindAllString(sec, -1)); len(rows) != want || want != seedRegistryRows {
		t.Fatalf("registry rows parsed %d, VALUES rows %d, want %d", len(rows), want, seedRegistryRows)
	}
	var out []pe.Feature
	for _, r := range rows {
		out = append(out, pe.Feature{Key: r[1], Kind: r[2], Default: json.RawMessage(strings.ReplaceAll(r[3], "''", "'"))})
	}
	return out
}
