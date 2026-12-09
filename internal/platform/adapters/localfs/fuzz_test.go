package localfs

import (
	"strings"
	"testing"

	"github.com/manish96170/draqen-api/internal/platform/ports/objectstore"
)

func FuzzRelPathStaysFlat(f *testing.F) {
	for _, s := range []string{"a", "../x", "a/b", "\x00", "é", strings.Repeat("a", 2000), "%2e%2e", "a\\..\\b"} {
		f.Add(s)
	}
	f.Fuzz(func(t *testing.T, key string) {
		dir, name := relPath(objectstore.Files, key)
		if !objName.MatchString(name) || dir != "files/"+name[:2] || strings.Contains(dir+name, "..") {
			t.Fatalf("bad mapping %q %q", dir, name)
		}
		if d2, n2 := relPath(objectstore.Files, key); d2 != dir || n2 != name {
			t.Fatal("not deterministic")
		}
	})
}

func FuzzKeysRoundTripOrAreRejected(f *testing.F) {
	for _, s := range []string{"a", "a/b", "../x", "é/\u0301", "a\x00", strings.Repeat("é", 600), "//", "."} {
		f.Add(s)
	}
	s, _, _ := newStore(f)
	f.Fuzz(func(t *testing.T, key string) {
		_, err := s.Put(bg, objectstore.Files, key, strings.NewReader("v"), objectstore.PutOpts{})
		valid := objectstore.ValidateKey(key) == nil
		if valid != (err == nil) {
			t.Fatalf("valid=%v err=%v", valid, err)
		}
		if valid && getS(t, s, key) != "v" {
			t.Fatal("round trip")
		}
	})
}
