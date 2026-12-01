//go:build dbtest

package security

import (
	"os"
	"path/filepath"
	"regexp"
	"strings"
	"testing"

	"github.com/manish96170/draqen-api/internal/platform/testkit"
)

// F00-U97 has landed once the rate limiter has a Postgres store: a non-test .go file of internal/platform/ratelimit that declares a type
// whose name ends in PgStore, or calls the ops.limiter_* definer functions. Until then the limiter reaches the table through no code.
var u97Marker = regexp.MustCompile(`(?m)^type\s+\w*PgStore\b|ops\.limiter_(merge|read)_bucket`)

func repoRoot() string {
	wd, _ := os.Getwd()
	for d := wd; d != filepath.Dir(d); d = filepath.Dir(d) {
		if _, err := os.Stat(filepath.Join(d, "go.mod")); err == nil {
			return d
		}
	}
	return ""
}

// pgLimiterLandedIn reports whether the package directory holds the marker. An unreadable directory counts as landed: the check fails closed.
func pgLimiterLandedIn(dir string) bool {
	ents, err := os.ReadDir(dir)
	if err != nil {
		return true
	}
	for _, e := range ents {
		if e.IsDir() || !strings.HasSuffix(e.Name(), ".go") || strings.HasSuffix(e.Name(), "_test.go") {
			continue
		}
		b, err := os.ReadFile(filepath.Join(dir, e.Name()))
		if err != nil || u97Marker.Match(b) {
			return true
		}
	}
	return false
}

func pgLimiterLanded() bool {
	return pgLimiterLandedIn(filepath.Join(repoRoot(), "internal", "platform", "ratelimit"))
}

func TestU97PredicateIsFalseNowAndFlipsOnAFixture(t *testing.T) {
	if pgLimiterLanded() {
		t.Fatal("F00-U97 marker found in internal/platform/ratelimit: remove the rate_limit_buckets exemptions")
	}
	dir := t.TempDir()
	write := func(name, body string) {
		if err := os.WriteFile(filepath.Join(dir, name), []byte(body), 0o600); err != nil {
			t.Fatal(err)
		}
	}
	write("bucket.go", "package ratelimit\n\ntype MemStore struct{}\n")
	write("pgstore_test.go", "package ratelimit\n\ntype PgStore struct{}\n")
	if pgLimiterLandedIn(dir) {
		t.Fatal("a test file or an unrelated store must not count as landed")
	}
	write("pgstore.go", "package ratelimit\n\ntype PgStore struct{}\n")
	if !pgLimiterLandedIn(dir) {
		t.Fatal("a non-test PgStore declaration must flip the predicate")
	}
	os.Remove(filepath.Join(dir, "pgstore.go"))
	write("use.go", "package ratelimit\n\nconst q = `SELECT * FROM ops.limiter_merge_bucket($1)`\n")
	if !pgLimiterLandedIn(dir) {
		t.Fatal("a call of ops.limiter_merge_bucket must flip the predicate")
	}
	if !pgLimiterLandedIn(filepath.Join(dir, "missing")) {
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
