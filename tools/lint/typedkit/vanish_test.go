package typedkit

import (
	"os"
	"path/filepath"
	"strings"
	"testing"
)

func vanishApp(t *testing.T) string {
	root := mod(t, map[string]string{"dep.go": "package dep\n\ntype Cache struct{}\n"}, useDep)
	write(t, root, "internal/zbad/bad.go", "package zbad\n\nvar X int\n")
	return root
}

// A package that disappears while the loader has already enumerated it must make Load fail, never succeed on a smaller tree.
func TestLoadFailsWhenEnumeratedPackageVanishes(t *testing.T) {
	root := vanishApp(t)
	once := false
	_, err := Load(root, func(rel string) bool {
		if rel == "internal/svc/svc.go" && !once {
			once = true
			_ = os.RemoveAll(filepath.Join(root, "internal/zbad"))
		}
		return strings.HasPrefix(rel, "internal/")
	})
	if err == nil || !strings.Contains(err.Error(), "internal/zbad") {
		t.Fatalf("want failure naming internal/zbad, got %v", err)
	}
}

// A file deleted between listing and parsing keeps its error identity, so the whole analysis reruns and then fails closed.
func TestLoadFileVanishingMidParseIsRerunNotUnparseable(t *testing.T) {
	root := vanishApp(t)
	bad := filepath.Join(root, "internal/zbad/bad.go")
	passes := 0
	_, err := Load(root, func(rel string) bool {
		if rel == "internal/svc/svc.go" {
			passes++
		}
		if rel == "internal/zbad/bad.go" {
			_ = os.Remove(bad)
			return true
		}
		return strings.HasPrefix(rel, "internal/")
	})
	if err == nil || passes != 2 {
		t.Fatalf("want a failure after exactly 2 passes, got passes=%d err=%v", passes, err)
	}
}
