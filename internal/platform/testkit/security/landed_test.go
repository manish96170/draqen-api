//go:build dbtest

package security

import (
	"errors"
	"io/fs"
	"os"
	"path/filepath"
	"testing"

	"github.com/manish96170/draqen-api/internal/platform/testkit"
)

// u97PGStoreMarker is owned by F00-U97. Its presence is U97's acceptance criterion and ends the temporary rate_limit_buckets exemptions.
// A similarly named type, package or SQL string is never evidence that an arbitrary future implementation has landed.
const u97PGStoreMarker = ".u97-pgstore-landed"

func repoRoot() string {
	wd, _ := os.Getwd()
	for d := wd; d != filepath.Dir(d); d = filepath.Dir(d) {
		if _, err := os.Stat(filepath.Join(d, "go.mod")); err == nil {
			return d
		}
	}
	return ""
}

// pgLimiterLandedIn reports whether U97's authoritative marker exists. An unreadable marker fails closed so a filesystem error cannot retain
// an exemption past its removal condition.
func pgLimiterLandedIn(dir string) bool {
	_, err := os.ReadFile(filepath.Join(dir, u97PGStoreMarker))
	return err == nil || !errors.Is(err, fs.ErrNotExist)
}

func pgLimiterLanded() bool {
	return pgLimiterLandedIn(filepath.Join(repoRoot(), "internal", "platform", "ratelimit"))
}

func TestU97PredicateFlipsOnAFixtureAndTheMarkerLanded(t *testing.T) {
	if !pgLimiterLanded() {
		t.Fatal("F00-U97 marker missing in internal/platform/ratelimit: the Postgres store of the limiter landed with it")
	}
	cases := []struct {
		name  string
		files map[string]string
		want  bool
	}{
		{"absent", map[string]string{}, false},
		{"similarly named Postgres store", map[string]string{"pgstore.go": "package ratelimit\n\ntype PgStore struct{}\n"}, false},
		{"similarly named definer SQL", map[string]string{"pg/store.go": "package pg\n\nconst fn = `ops.limiter_merge_bucket`\n"}, false},
		{"authoritative marker", map[string]string{u97PGStoreMarker: "F00-U97\n"}, true},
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
	dir := t.TempDir()
	if err := os.Mkdir(filepath.Join(dir, u97PGStoreMarker), 0o700); err != nil {
		t.Fatal(err)
	}
	if !pgLimiterLandedIn(dir) {
		t.Fatal("an unreadable marker must fail closed")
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

// U97-02: with the marker in place no exemption bound to U97 survives, and one that did would fail the run.
func TestNoU97ExemptionSurvivesTheMarker(t *testing.T) {
	if !pgLimiterLanded() {
		t.Fatal("marker missing")
	}
	for k := range events {
		t.Errorf("event %s survives: the U97 exemptions end with the marker", k)
	}
	if len(inertPolicy) != 0 {
		t.Errorf("inert policies remain: %v", inertPolicy)
	}
	const k = "seedPlan:public.rate_limit_buckets"
	events[k] = event{"F00-U97 lands", pgLimiterLanded}
	defer delete(events, k)
	_, e := newEnv(t, testkit.Options{})
	mustContain(t, listed(t, e), `approval `+k+`: event "F00-U97 lands" occurred: remove the exemption`)
}

// U97-07 and R2-05: the pin follows the recorded phase. Contracted (the contract file's DDL and the row the runner writes for it): the policy gone is
// accepted, any policy back (the old one too) and any rogue one fails. Not contracted: the exact pin is required and its absence fails.
func TestSuiteFollowsTheRecordedContractPhase(t *testing.T) {
	sql, err := os.ReadFile(filepath.Join(repoRoot(), "db", "migrations", "platform", "20260101000640_system_buckets_drop.contract.sql"))
	if err != nil {
		t.Fatal(err)
	}
	record := `;INSERT INTO platform.schema_migrations (module, version, name, phase, checksum, release, duration_ms) VALUES ('platform', 20260101000640, 'x', 'contract', 'x', '0.0.2', 0);`
	old := `;CREATE POLICY system_buckets ON public.rate_limit_buckets TO draqen_system USING (true) WITH CHECK (true)`
	if f := staticMutated(t, string(sql)+record); len(f) > 0 {
		t.Fatalf("the suite rejects the schema after the recorded contract migration: %v", f)
	}
	mustContain(t, staticMutated(t, string(sql)+record+old), "policy returned after the contract migration")
	mustContain(t, staticMutated(t, string(sql)+record+`;CREATE POLICY rogue ON public.rate_limit_buckets TO draqen_system USING (true)`), "public.rate_limit_buckets|rogue: policy TO draqen_system is not pinned")
	mustContain(t, staticMutated(t, `DROP POLICY system_buckets ON public.rate_limit_buckets`), "pinned policy is gone")
}
