package localkey

import (
	"bytes"
	"encoding/hex"
	"fmt"
	"io/fs"
	"os"
	"path/filepath"
	"runtime"
	"strings"
	"sync"
	"testing"

	"github.com/manish96170/draqen-api/internal/platform/ports"
)

func TestFilesAndDirectoriesAreOwnerOnly(t *testing.T) {
	if runtime.GOOS == "windows" {
		t.Skip("no unix modes")
	}
	f := newFixture(t, "k")
	_, _ = f.box.Rotate(bg, "k")
	n := 0
	_ = filepath.WalkDir(f.dir, func(p string, d fs.DirEntry, _ error) error {
		st, _ := os.Lstat(p)
		wantMode := fs.FileMode(0o400)
		if d.IsDir() {
			wantMode = 0o700
		}
		if st.Mode().Perm() != wantMode {
			t.Errorf("%s: %v want %v", filepath.Base(p), st.Mode().Perm(), wantMode)
		}
		n++
		return nil
	})
	if n != 3 {
		t.Fatalf("entries %d, want dir + 2 versions (no temp files)", n)
	}
	loose := filepath.Join(f.dir, fileName("k", 2))
	_ = os.Chmod(loose, 0o644)
	if _, _, err := f.box.GenerateDEK(bg, "k", nil); ports.KindOf(err) != ports.KindDenied {
		t.Fatalf("group-readable key file accepted: %v", err)
	}
}

func TestNoKeyMaterialInErrorsOrFormatting(t *testing.T) {
	f := newFixture(t, "k")
	plain, w, _ := f.box.GenerateDEK(bg, "k", nil)
	_, err := f.box.Unwrap(bg, "k", w, []byte("wrong"))
	kek, _ := os.ReadFile(filepath.Join(f.dir, fileName("k", 1)))
	all := fmt.Sprintf("%v %+v %#v %s %v", err, f.box, f.box, f.box, f.dir)
	for _, secret := range [][]byte{plain, f.master, w, kek} {
		if strings.Contains(all, string(secret)) || strings.Contains(all, hex.EncodeToString(secret)) {
			t.Fatal("key material in output")
		}
	}
}

func TestCloseWipesTheMasterKey(t *testing.T) {
	f := newFixture(t, "k")
	m := f.box.master
	_ = f.box.Close()
	if !bytes.Equal(m, make([]byte, 32)) {
		t.Fatal("master key not wiped")
	}
}

func TestConcurrentUseIsRaceFree(t *testing.T) {
	f := newFixture(t, "k")
	var wg sync.WaitGroup
	for i := 0; i < 12; i++ {
		wg.Add(1)
		go func() {
			defer wg.Done()
			p, w, err := f.box.GenerateDEK(bg, "k", nil)
			if err == nil {
				_, err = f.box.Unwrap(bg, "k", w, nil)
			}
			if i%4 == 0 {
				_, _ = f.box.Rotate(bg, "k")
			}
			if err != nil || len(p) != 32 {
				t.Error(err)
			}
		}()
	}
	wg.Wait()
}
