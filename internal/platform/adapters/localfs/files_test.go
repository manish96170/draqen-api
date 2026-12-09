package localfs

import (
	"io/fs"
	"os"
	"path/filepath"
	"runtime"
	"strings"
	"testing"

	"github.com/manish96170/draqen-api/internal/platform/ports/objectstore"
)

func TestModesAreOwnerOnly(t *testing.T) {
	if runtime.GOOS == "windows" {
		t.Skip("no unix modes")
	}
	s, _, root := newStore(t)
	putS(t, s, "k", "v", objectstore.PutOpts{})
	n := 0
	_ = filepath.WalkDir(root, func(p string, d fs.DirEntry, err error) error {
		st, _ := os.Lstat(p)
		want := fs.FileMode(0o600)
		if d.IsDir() {
			want = 0o700
		}
		if st.Mode().Perm() != want {
			t.Errorf("%s: %v want %v", strings.TrimPrefix(p, root), st.Mode().Perm(), want)
		}
		n++
		return nil
	})
	if n < 8 {
		t.Fatalf("walked %d entries", n)
	}
}

func TestProbeAndRedaction(t *testing.T) {
	s, _, root := newStore(t)
	if err := s.Probe(bg); err != nil {
		t.Fatal(err)
	}
	if es, _ := os.ReadDir(root); len(es) != 5 {
		t.Fatalf("probe left files: %d", len(es))
	}
	if p := s.Provider(); p != "localfs" || s.Caps().Has(objectstore.CapObjectLock) || !s.Caps().Has(objectstore.CapConditionalPut) {
		t.Fatalf("provider %s caps %v", p, s.Caps())
	}
	putS(t, s, "k", "sensitive-body", objectstore.PutOpts{})
	if str := s.String() + s.GoString(); strings.Contains(str, root) || strings.Contains(str, "sensitive") {
		t.Fatal("formatting leaks")
	}
}
