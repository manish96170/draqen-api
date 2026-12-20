package entitlements_test

import (
	"encoding/json"
	"os"
	"regexp"
	"strings"

	"github.com/manish96170/draqen-api/internal/entitlements"
	pe "github.com/manish96170/draqen-api/internal/platform/entitlements"
)

const seedFile = "../../db/migrations/platform/20260101000310_platform_seeds.sql"

var planOrder = []string{"free", "pro", "plus", "enterprise", "internal"}

func readSeed() string {
	b, err := os.ReadFile(seedFile)
	if err != nil {
		panic(err)
	}
	return string(b)
}

// seedMatrix is parsed from the platform seed migration (plan_entitlements rows), so the fixture cannot drift from the real matrix.
// Licensable holds docs.collab (platform 20261215020200) and the keys the unit tests use to exercise the licence layer.
func seedMatrix() entitlements.Matrix {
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
	re := regexp.MustCompile(`(?m)^\s+\('(free|pro|plus|enterprise|internal)', '([^']+)', '(.*)'\)`)
	for _, r := range re.FindAllStringSubmatch(readSeed(), -1) {
		m.Values[r[1]][r[2]] = json.RawMessage(r[3])
	}
	return m
}

// seedFeatures is the feature_registry seed: key, kind and default value of every row.
func seedFeatures() []pe.Feature {
	s := readSeed()
	i := strings.Index(s, "INSERT INTO feature_registry")
	j := strings.Index(s[i:], "ON CONFLICT")
	re := regexp.MustCompile(`(?m)^\s+\('([^']+)', '(boolean|limit|enum|quota)', (?:NULL|'[^']*'), '(?:[^']|'')*', '((?:[^']|'')*)',`)
	var out []pe.Feature
	for _, r := range re.FindAllStringSubmatch(s[i:i+j], -1) {
		out = append(out, pe.Feature{Key: r[1], Kind: r[2], Default: json.RawMessage(strings.ReplaceAll(r[3], "''", "'"))})
	}
	return out
}
