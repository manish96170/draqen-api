package localfs

import (
	"errors"
	"os"
	"path/filepath"
	"strings"
	"syscall"
	"testing"

	"github.com/manish96170/draqen-api/internal/platform/ports"
	"github.com/manish96170/draqen-api/internal/platform/ports/objectstore"
)

func damage(t *testing.T, s *Store, root, k string) {
	t.Helper()
	putS(t, s, k, "body", objectstore.PutOpts{})
	d, n := relPath(objectstore.Files, k)
	p := filepath.Join(root, d, n)
	b, _ := os.ReadFile(p)
	_ = os.WriteFile(p, b[:len(b)-3], 0o600)
}

func TestDamagedObjectsAreIntegrityErrors(t *testing.T) {
	s, _, root := newStore(t, func(c *Config) { c.BestEffortRetention = false })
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
			t.Errorf("%d: without retention a damaged object must be deletable: %v", i, err)
		}
	}
	damage(t, s, root, "z")
	putS(t, s, "z", "repaired", objectstore.PutOpts{})
}

func TestDamagedObjectHasUnknownRetentionSoItIsKept(t *testing.T) {
	s, _, root := newStore(t)
	damage(t, s, root, "z")
	if err := s.Delete(bg, objectstore.Files, "z"); ports.KindOf(err) != ports.KindIntegrity {
		t.Fatalf("delete over damaged: %v", err)
	}
	_, err := s.Put(bg, objectstore.Files, "z", strings.NewReader("x"), objectstore.PutOpts{})
	if ports.KindOf(err) != ports.KindIntegrity {
		t.Fatalf("overwrite over damaged: %v", err)
	}
	_, err = s.Put(bg, objectstore.Files, "z", strings.NewReader("x"), objectstore.PutOpts{IfNoneMatch: true})
	if ports.KindOf(err) != ports.KindConflict {
		t.Fatalf("create-only over damaged: %v", err)
	}
	d, n := relPath(objectstore.Files, "z")
	if _, err := os.Lstat(filepath.Join(root, d, n)); err != nil {
		t.Fatal("damaged file was removed")
	}
}

func TestDirectorySyncErrorClassification(t *testing.T) {
	for _, ok := range []error{nil, syscall.EINVAL, syscall.ENOTSUP, &os.PathError{Op: "sync", Err: syscall.EINVAL}} {
		if syncErr(ok) != nil {
			t.Errorf("%v must be tolerated", ok)
		}
	}
	for _, bad := range []error{syscall.EIO, syscall.ENOSPC, errors.New("x /secret/path")} {
		if err := syncErr(bad); ports.KindOf(err) != ports.KindUnavailable || strings.Contains(err.Error(), "secret") {
			t.Errorf("%v: %v", bad, err)
		}
	}
}

func TestNewShardDirectoryIsCreatedAndSynced(t *testing.T) {
	s, _, root := newStore(t)
	d, _ := relPath(objectstore.Files, "k")
	if err := s.ensureDir(d); err != nil {
		t.Fatal(err)
	}
	if st, err := os.Stat(filepath.Join(root, d)); err != nil || st.Mode().Perm() != 0o700 {
		t.Fatalf("%v %v", st, err)
	}
	if err := s.ensureDir(d); err != nil {
		t.Fatal(err)
	}
	if err := s.syncDir("files/missing"); ports.KindOf(err) != ports.KindNotFound {
		t.Fatalf("sync of a missing directory must fail: %v", err)
	}
}
