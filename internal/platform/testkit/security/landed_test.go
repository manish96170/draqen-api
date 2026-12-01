//go:build dbtest

package security

import (
	"io/fs"
	"os"
	"path/filepath"
	"regexp"
	"strings"
	"testing"

	"github.com/manish96170/draqen-api/internal/platform/testkit"
)

// F00-U97 has landed once the rate limiter has a Postgres store: any non-test .go file below internal/platform/ratelimit (subpackages
// included; testdata and the in-memory storetest package are skipped) that declares a type named like (pg|postgres)...store, or mentions the
// definer functions limiter_merge_bucket / limiter_read_bucket in any form (quoted identifiers and string constants included).
var (
	u97Type = regexp.MustCompile(`(?im)^\s*(type\s+)?(pg|postgres)\w*store\s+(struct|interface)\b`)
	u97SQL  = regexp.MustCompile(`(?i)limiter_(merge|read)_bucket`)
)

func repoRoot() string {
	wd, _ := os.Getwd()
	for d := wd; d != filepath.Dir(d); d = filepath.Dir(d) {
		if _, err := os.Stat(filepath.Join(d, "go.mod")); err == nil {
			return d
		}
	}
	return ""
}

// pgLimiterLandedIn reports whether the package tree holds the marker. An unreadable tree or file counts as landed: the check fails closed.
func pgLimiterLandedIn(dir string) bool {
	found := false
	err := filepath.WalkDir(dir, func(p string, d fs.DirEntry, err error) error {
		switch {
		case err != nil:
			found = true
			return err
		case d.IsDir() && (d.Name() == "testdata" || d.Name() == "storetest"):
			return filepath.SkipDir
		case d.IsDir() || !strings.HasSuffix(p, ".go") || strings.HasSuffix(p, "_test.go"):
			return nil
		}
		b, rerr := os.ReadFile(p)
		if rerr != nil || u97Type.Match(b) || u97SQL.Match(b) {
			found = true
			return fs.SkipAll
		}
		return nil
	})
	return found || err != nil
}

func pgLimiterLanded() bool {
	return pgLimiterLandedIn(filepath.Join(repoRoot(), "internal", "platform", "ratelimit"))
}

func TestU97PredicateIsFalseNowAndFlipsOnAFixture(t *testing.T) {
	if pgLimiterLanded() {
		t.Fatal("F00-U97 marker found in internal/platform/ratelimit: remove the rate_limit_buckets exemptions")
	}
	cases := []struct {
		name  string
		files map[string]string
		want  bool
	}{
		{"unrelated type", map[string]string{"bucket.go": "package ratelimit\n\ntype MemStore struct{}\ntype Storage struct{}\n"}, false},
		{"test file only", map[string]string{"pg_test.go": "package ratelimit\n\ntype PgStore struct{}\nconst q = `ops.limiter_merge_bucket`\n"}, false},
		{"in-memory storetest package", map[string]string{"storetest/s.go": "package storetest\n\ntype PgStore struct{}\n"}, false},
		{"testdata", map[string]string{"testdata/s.go": "package x\n\nconst q = `limiter_read_bucket`\n"}, false},
		{"PgStore in the package", map[string]string{"pgstore.go": "package ratelimit\n\ntype PgStore struct{}\n"}, true},
		{"PostgresStore in a subpackage", map[string]string{"pg/store.go": "package pg\n\ntype PostgresStore struct{ x int }\n"}, true},
		{"grouped type declaration", map[string]string{"s.go": "package ratelimit\n\ntype (\n\tPGBucketStore struct{}\n)\n"}, true},
		{"quoted SQL", map[string]string{"s.go": "package ratelimit\n\nconst q = `SELECT * FROM ops.\"limiter_merge_bucket\"($1)`\n"}, true},
		{"string constant of the read function", map[string]string{"deep/x/s.go": "package x\n\nconst fn = \"limiter_READ_bucket\"\n"}, true},
	}
	for _, c := range cases {
		dir := t.TempDir()
		for name, body := range c.files {
			p := filepath.Join(dir, name)
			if err := os.MkdirAll(filepath.Dir(p), 0o700); err != nil {
				t.Fatal(err)
			}
			if err := os.WriteFile(p, []byte(body), 0o600); err != nil {
				t.Fatal(err)
			}
		}
		if got := pgLimiterLandedIn(dir); got != c.want {
			t.Errorf("%s: landed = %v, want %v", c.name, got, c.want)
		}
	}
	if !pgLimiterLandedIn(filepath.Join(t.TempDir(), "missing")) {
		t.Fatal("an unreadable package must fail closed")
	}
}

func TestEventApprovalsFailTheRun(t *testing.T) {
	const k = "exempt:public.plans"
	a := approvals[k]
	defer func() { delete(events, k) }()
	_, e := newEnv(t, testkit.Options{})
	events[k] = event{"F00-U97 lands", func() bool { return true }}
	mustContain(t, listed(t, e), `approval `+k+`: event "F00-U97 lands" occurred: remove the exemption`)
	events[k] = event{"F00-U97 lands", nil}
	mustContain(t, listed(t, e), "event of "+k+" has no name or no landed predicate")
	events[k] = event{"never", func() bool { return false }}
	approvals[k] = approval{a.owner, "2020-01-01", a.cols, a.removal}
	defer func() { approvals[k] = a }()
	mustContain(t, listed(t, e), "exempt entry public.plans needs a live approval")
}
