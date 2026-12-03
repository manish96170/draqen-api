package main

import (
	"os"
	"path/filepath"
	"sort"
	"strings"
	"testing"

	"github.com/manish96170/draqen-api/internal/platform/migrate"
	"github.com/manish96170/draqen-api/internal/platform/migrate/sqlscan"
)

// allRules is every rule the lint can report; each has at least one failing fixture (TestEveryRuleHasAFixture).
var allRules = []string{"inventory", "search-path", "public-execute", "grantee", "owner", "volatility", "workspace-arg", "moved",
	"dynamic-ddl", "partition-rls", "partition-policy", "partition-grants"}

func fixtures(t *testing.T) []string {
	t.Helper()
	fs, err := filepath.Glob("testdata/*.sql")
	if err != nil || len(fs) == 0 {
		t.Fatalf("no fixtures: %v", err)
	}
	return fs
}

// expected reads the first line `-- expect: rule[,rule]` or `-- expect: none`.
func expected(t *testing.T, src string) map[string]bool {
	t.Helper()
	line, _, _ := strings.Cut(src, "\n")
	v, ok := strings.CutPrefix(line, "-- expect: ")
	if !ok {
		t.Fatalf("fixture has no expect line: %q", line)
	}
	want := map[string]bool{}
	for _, r := range strings.Split(v, ",") {
		if r != "none" {
			want[strings.TrimSpace(r)] = true
		}
	}
	return want
}

func parse(t *testing.T, rel, src string) srcFile {
	t.Helper()
	if _, err := migrate.ParseFile("platform", "20260101000900_fixture.sql", []byte(src)); err != nil {
		t.Fatalf("%s is not a valid migration: %v", rel, err)
	}
	res, err := sqlscan.Scan(src)
	if err != nil {
		t.Fatalf("%s: %v", rel, err)
	}
	return srcFile{rel, up(res.Stmts)}
}

func ruleSet(fs []finding) map[string]bool {
	m := map[string]bool{}
	for _, f := range fs {
		m[f.Rule] = true
	}
	return m
}

func keys(m map[string]bool) string {
	var s []string
	for k := range m {
		s = append(s, k)
	}
	sort.Strings(s)
	return strings.Join(s, ",")
}

func TestFixtures(t *testing.T) {
	for _, p := range fixtures(t) {
		t.Run(filepath.Base(p), func(t *testing.T) {
			b, err := os.ReadFile(p)
			if err != nil {
				t.Fatal(err)
			}
			res, err := analyse([]srcFile{parse(t, p, string(b))}, false)
			if err != nil {
				t.Fatal(err)
			}
			if got, want := keys(ruleSet(res.Findings)), keys(expected(t, string(b))); got != want {
				t.Fatalf("rules %q, want %q\n%v", got, want, res.Findings)
			}
		})
	}
}

func TestEveryRuleHasAFixture(t *testing.T) {
	seen := map[string]bool{}
	for _, p := range fixtures(t) {
		b, _ := os.ReadFile(p)
		for r := range expected(t, string(b)) {
			seen[r] = true
		}
	}
	for _, r := range allRules {
		if !seen[r] {
			t.Errorf("rule %s has no failing fixture", r)
		}
	}
	for r := range seen {
		if !strings.Contains(strings.Join(allRules, ","), r) {
			t.Errorf("fixture expects unknown rule %s", r)
		}
	}
}
