package localfs

import (
	"context"
	"errors"
	"io"
	"os"
	"path/filepath"
	"strings"
	"testing"
	"time"

	"github.com/manish96170/draqen-api/internal/platform/ports"
	"github.com/manish96170/draqen-api/internal/platform/ports/objectstore"
)

func tmpFiles(t *testing.T, root string) []string {
	t.Helper()
	var out []string
	_ = filepath.WalkDir(root, func(p string, d os.DirEntry, _ error) error {
		if d != nil && strings.HasPrefix(d.Name(), tmpPrefix) {
			out = append(out, p)
		}
		return nil
	})
	return out
}

type failing struct{ n int }

func (f *failing) Read(p []byte) (int, error) {
	if f.n == 0 {
		return 0, errors.New("boom /secret/path")
	}
	f.n--
	return copy(p, "abcd"), nil
}

func TestFailedPutsLeaveNoTempAndKeepTheOldObject(t *testing.T) {
	s, _, root := newStore(t, func(c *Config) { c.MaxPutBytes = 100 })
	putS(t, s, "k", "old", objectstore.PutOpts{})
	_, err := s.Put(bg, objectstore.Files, "k", &failing{n: 2}, objectstore.PutOpts{})
	if ports.KindOf(err) != ports.KindUnavailable || strings.Contains(err.Error(), "secret") {
		t.Fatalf("reader error: %v", err)
	}
	_, err = s.Put(bg, objectstore.Files, "k", strings.NewReader(strings.Repeat("x", 101)), objectstore.PutOpts{})
	if ports.KindOf(err) != ports.KindLimit {
		t.Fatalf("limit: %v", err)
	}
	putS(t, s, "k", strings.Repeat("x", 100), objectstore.PutOpts{})
	_, err = s.Put(bg, objectstore.Files, "k", strings.NewReader("y"), objectstore.PutOpts{RetainUntil: t0.Add(time.Hour)})
	if ports.KindOf(err) != ports.KindConflict {
		t.Fatalf("create-only over existing: %v", err)
	}
	if got := tmpFiles(t, root); len(got) != 0 {
		t.Fatalf("temp files left: %v", got)
	}
	if getS(t, s, "k") != strings.Repeat("x", 100) {
		t.Fatal("old object damaged")
	}
}

func TestCrashLeftoversAreInvisibleAndSwept(t *testing.T) {
	s, clk, root := newStore(t)
	putS(t, s, "k", "v", objectstore.PutOpts{})
	d, n := relPath(objectstore.Files, "k")
	stale := filepath.Join(root, d, tmpPrefix+"deadbeef")
	junk := filepath.Join(root, d, strings.Repeat("a", 64))
	if err := os.WriteFile(stale, []byte("half written"), 0o600); err != nil {
		t.Fatal(err)
	}
	if err := os.WriteFile(junk, []byte("not an object"), 0o600); err != nil {
		t.Fatal(err)
	}
	if page, _, err := s.List(bg, objectstore.Files, "", "", 10); err != nil || len(page) != 1 || page[0].Key != "k" {
		t.Fatalf("%+v %v", page, err)
	}
	if _, err := s.Sweep(bg, time.Second); err == nil {
		t.Fatal("tiny age accepted")
	}
	if c, _ := s.Sweep(bg, time.Hour); c != 0 {
		t.Fatalf("fresh temp swept: %d", c)
	}
	old := time.Now().Add(-48 * time.Hour)
	_ = os.Chtimes(stale, old, old)
	clk.Set(time.Now().Add(time.Minute))
	if c, err := s.Sweep(bg, time.Hour); err != nil || c != 1 {
		t.Fatalf("sweep %d %v", c, err)
	}
	if _, err := os.Lstat(filepath.Join(root, d, n)); err != nil {
		t.Fatal("sweep removed an object")
	}
}

func TestDamagedObjectsAreIntegrityErrors(t *testing.T) {
	s, _, root := newStore(t)
	for i, mut := range []func([]byte) []byte{
		func(b []byte) []byte { return b[:len(b)-3] },
		func(b []byte) []byte { return b[:2] },
		func(b []byte) []byte { b[len(b)-1] ^= 1; return b },
		func(b []byte) []byte { return append([]byte("junk"), b...) },
	} {
		k := string(rune('a' + i))
		putS(t, s, k, "body", objectstore.PutOpts{})
		d, n := relPath(objectstore.Files, k)
		p := filepath.Join(root, d, n)
		b, _ := os.ReadFile(p)
		_ = os.WriteFile(p, mut(b), 0o600)
		if _, err := s.Head(bg, objectstore.Files, k); ports.KindOf(err) != ports.KindIntegrity {
			t.Errorf("%d: %v", i, err)
		}
		if err := s.Delete(bg, objectstore.Files, k); err != nil {
			t.Errorf("%d: damaged object must be deletable: %v", i, err)
		}
	}
}

func TestReadStopsAtCancellation(t *testing.T) {
	s, _, _ := newStore(t)
	putS(t, s, "k", strings.Repeat("x", 3*chunk), objectstore.PutOpts{})
	ctx, cancel := context.WithCancel(bg)
	rc, _, err := s.Get(ctx, objectstore.Files, "k", objectstore.GetOpts{})
	if err != nil {
		t.Fatal(err)
	}
	defer func() { _ = rc.Close() }()
	buf := make([]byte, 10)
	if _, err := rc.Read(buf); err != nil {
		t.Fatal(err)
	}
	cancel()
	if _, err := io.ReadAll(rc); !errors.Is(err, ports.ErrTimeout) || !errors.Is(err, context.Canceled) {
		t.Fatalf("got %v", err)
	}
}
