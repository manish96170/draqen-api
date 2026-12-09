package localfs

import (
	"os"
	"path/filepath"
	"strings"
	"testing"

	"github.com/manish96170/draqen-api/internal/platform/clock"
	"github.com/manish96170/draqen-api/internal/platform/ports"
	"github.com/manish96170/draqen-api/internal/platform/ports/objectstore"
)

func TestTraversalKeysAreRejectedAndWriteNothing(t *testing.T) {
	s, _, root := newStore(t)
	outside := filepath.Join(filepath.Dir(root), "outside")
	for _, k := range []string{"../outside", "a/../../outside", "..", ".", "a/./b", "/etc/passwd", "a\x00b", "a\nb", strings.Repeat("a", 1025)} {
		_, err := s.Put(bg, objectstore.Files, k, strings.NewReader("x"), objectstore.PutOpts{})
		if ports.KindOf(err) != ports.KindInvalid {
			t.Errorf("%q: %v", k, err)
		}
	}
	if _, err := os.Lstat(outside); err == nil {
		t.Fatal("a file appeared outside the root")
	}
}

func TestDotAndSlashKeysThatAreLegalStayInsideRoot(t *testing.T) {
	s, _, root := newStore(t)
	for _, k := range []string{"...", "a/...", "..a", "a..", "a//b", "a/", "%2e%2e/x", `a\..\b`, "C:/x"} {
		putS(t, s, k, "v", objectstore.PutOpts{})
		if getS(t, s, k) != "v" {
			t.Errorf("%q", k)
		}
	}
	_ = filepath.WalkDir(root, func(p string, _ os.DirEntry, _ error) error {
		if !strings.HasPrefix(p, root) {
			t.Errorf("escaped: %s", p)
		}
		return nil
	})
}

func TestKeysDifferingOnlyInUnicodeFormOrCaseAreDistinct(t *testing.T) {
	s, _, _ := newStore(t)
	nfc, nfd := "caf\u00e9", "cafe\u0301"
	putS(t, s, nfc, "nfc", objectstore.PutOpts{})
	putS(t, s, nfd, "nfd", objectstore.PutOpts{})
	putS(t, s, "Key", "upper", objectstore.PutOpts{})
	putS(t, s, "key", "lower", objectstore.PutOpts{})
	if getS(t, s, nfc) != "nfc" || getS(t, s, nfd) != "nfd" || getS(t, s, "Key") != "upper" || getS(t, s, "key") != "lower" {
		t.Fatal("keys merged")
	}
}

func TestLongKeyAtLimitWorks(t *testing.T) {
	s, _, _ := newStore(t)
	k := strings.Repeat("é", 512)
	putS(t, s, k, "v", objectstore.PutOpts{})
	if getS(t, s, k) != "v" {
		t.Fatal("long key")
	}
}

func TestSymlinkedDirectoryOutOfRootIsRefused(t *testing.T) {
	s, _, root := newStore(t)
	putS(t, s, "k", "inside", objectstore.PutOpts{})
	dir, name := relPath(objectstore.Files, "k")
	outside := t.TempDir()
	if err := os.WriteFile(filepath.Join(outside, name), []byte("secret"), 0o600); err != nil {
		t.Fatal(err)
	}
	if err := os.RemoveAll(filepath.Join(root, dir)); err != nil {
		t.Fatal(err)
	}
	if err := os.Symlink(outside, filepath.Join(root, dir)); err != nil {
		t.Skip("symlinks unavailable")
	}
	if _, _, err := s.Get(bg, objectstore.Files, "k", objectstore.GetOpts{}); ports.KindOf(err) != ports.KindDenied {
		t.Fatalf("read through symlink: %v", err)
	}
	if _, err := s.Put(bg, objectstore.Files, "k", strings.NewReader("w"), objectstore.PutOpts{}); err == nil {
		t.Fatal("write through symlink")
	}
	if es, _ := os.ReadDir(outside); len(es) != 1 {
		t.Fatalf("outside directory was modified: %d entries", len(es))
	}
}

func TestSymlinkedObjectFileIsRefused(t *testing.T) {
	s, _, root := newStore(t)
	putS(t, s, "k", "inside", objectstore.PutOpts{})
	putS(t, s, "other", "other", objectstore.PutOpts{})
	dk, nk := relPath(objectstore.Files, "k")
	do, no := relPath(objectstore.Files, "other")
	_ = os.Remove(filepath.Join(root, dk, nk))
	if err := os.Symlink(filepath.Join(root, do, no), filepath.Join(root, dk, nk)); err != nil {
		t.Skip("symlinks unavailable")
	}
	if _, err := s.Head(bg, objectstore.Files, "k"); ports.KindOf(err) != ports.KindDenied {
		t.Fatalf("in-root symlink followed: %v", err)
	}
	if page, _, _ := s.List(bg, objectstore.Files, "", "", 10); len(page) != 1 || page[0].Key != "other" {
		t.Fatalf("list shows the link: %+v", page)
	}
}

func TestRenamedObjectFileIsDetected(t *testing.T) {
	s, _, root := newStore(t)
	putS(t, s, "a", "A", objectstore.PutOpts{})
	d, n := relPath(objectstore.Files, "a")
	d2, n2 := relPath(objectstore.Files, "b")
	_ = os.MkdirAll(filepath.Join(root, d2), 0o700)
	if err := os.Rename(filepath.Join(root, d, n), filepath.Join(root, d2, n2)); err != nil {
		t.Fatal(err)
	}
	if _, err := s.Head(bg, objectstore.Files, "b"); ports.KindOf(err) != ports.KindIntegrity {
		t.Fatalf("swapped object accepted: %v", err)
	}
}

func TestRootValidation(t *testing.T) {
	base := t.TempDir()
	real := filepath.Join(base, "real")
	_ = os.Mkdir(real, 0o700)
	link := filepath.Join(base, "link")
	_ = os.Symlink(real, link)
	open := filepath.Join(base, "open")
	_ = os.Mkdir(open, 0o755)
	_ = os.Chmod(open, 0o755)
	file := filepath.Join(base, "file")
	_ = os.WriteFile(file, nil, 0o600)
	for name, root := range map[string]string{"relative": "rel/dir", "unclean": real + "/../real", "symlink": link, "wide mode": open, "file": file, "empty": ""} {
		if _, err := New(Config{Root: root}, clock.Fake(t0)); err == nil {
			t.Errorf("%s accepted", name)
		}
	}
	if _, err := New(Config{Root: real}, nil); err == nil {
		t.Error("nil clock accepted")
	}
	s, err := New(Config{Root: filepath.Join(base, "made", "deep")}, clock.Fake(t0))
	if err != nil {
		t.Fatal(err)
	}
	_ = s.Close()
}
