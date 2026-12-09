package localfs

import (
	"context"
	"io"
	"path/filepath"
	"strings"
	"testing"
	"time"

	"github.com/manish96170/draqen-api/internal/platform/clock"
	"github.com/manish96170/draqen-api/internal/platform/ports/objectstore"
)

var (
	t0 = time.Date(2026, 1, 2, 3, 4, 5, 0, time.UTC)
	bg = context.Background()
)

func newStore(t testing.TB, mut ...func(*Config)) (*Store, *clock.FakeClock, string) {
	t.Helper()
	clk := clock.Fake(t0)
	cfg := Config{Root: filepath.Join(t.TempDir(), "objects"), BestEffortRetention: true}
	for _, m := range mut {
		m(&cfg)
	}
	s, err := New(cfg, clk)
	if err != nil {
		t.Fatal(err)
	}
	t.Cleanup(func() { _ = s.Close() })
	return s, clk, cfg.Root
}

func putS(t testing.TB, s objectstore.Store, key, body string, o objectstore.PutOpts) objectstore.Info {
	t.Helper()
	in, err := s.Put(bg, objectstore.Files, key, strings.NewReader(body), o)
	if err != nil {
		t.Fatalf("put %q: %v", key, err)
	}
	return in
}

func getS(t testing.TB, s objectstore.Store, key string) string {
	t.Helper()
	rc, _, err := s.Get(bg, objectstore.Files, key, objectstore.GetOpts{})
	if err != nil {
		t.Fatalf("get %q: %v", key, err)
	}
	defer func() { _ = rc.Close() }()
	b, err := io.ReadAll(rc)
	if err != nil {
		t.Fatal(err)
	}
	return string(b)
}
