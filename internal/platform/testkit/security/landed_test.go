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
