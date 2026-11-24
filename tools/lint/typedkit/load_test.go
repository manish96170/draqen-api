package typedkit

import (
	"go/types"
	"os"
	"path/filepath"
	"strings"
	"testing"
)

func write(t *testing.T, root, rel, body string) {
	t.Helper()
	p := filepath.Join(root, rel)
	if err := os.MkdirAll(filepath.Dir(p), 0o755); err != nil {
		t.Fatal(err)
	}
	if err := os.WriteFile(p, []byte(body), 0o644); err != nil {
		t.Fatal(err)
	}
}

// mod writes an app module that imports a replaced local module example.com/dep.
func mod(t *testing.T, dep map[string]string, app string) string {
	t.Helper()
	root := t.TempDir()
	write(t, root, "go.mod", "module example.com/app\n\ngo 1.22\n\nrequire example.com/dep v0.0.0\n\nreplace example.com/dep => ./dep\n")
	write(t, root, "dep/go.mod", "module example.com/dep\n\ngo 1.22\n")
	for f, b := range dep {
		write(t, root, "dep/"+f, b)
	}
	write(t, root, "internal/svc/svc.go", app)
	return root
}

const useDep = "package svc\n\nimport \"example.com/dep\"\n\nvar C dep.Cache\n"

func underlying(t *testing.T, root string) string {
	t.Helper()
	w, err := Load(root, func(rel string) bool { return strings.HasPrefix(rel, "internal/") })
	if err != nil {
		t.Fatalf("Load: %v", err)
	}
	return w.Pkgs[0].Types.Scope().Lookup("C").(*types.Var).Type().Underlying().String()
}

func TestTwoModuleRootsOneProcess(t *testing.T) {
	a := mod(t, map[string]string{"d.go": "package dep\n\ntype Cache = int\n"}, useDep)
	b := mod(t, map[string]string{"d.go": "package dep\n\ntype Cache = map[string]string\n"}, useDep)
	if got := underlying(t, a); got != "int" {
		t.Fatalf("root a: %s", got)
	}
	if got := underlying(t, b); got != "map[string]string" {
		t.Fatalf("root b reused root a's types: %s", got)
	}
}

func TestBuildTagsAreNotShared(t *testing.T) {
	for _, tag := range []string{"dbtest", "eventcat"} {
		dep := map[string]string{
			"on.go":  "//go:build " + tag + "\n\npackage dep\n\ntype Cache = map[string]string\n",
			"off.go": "//go:build !" + tag + "\n\npackage dep\n\ntype Cache = int\n",
		}
		root := mod(t, dep, useDep)
		if got := underlying(t, root); got != "int" {
			t.Fatalf("%s off: %s", tag, got)
		}
		t.Setenv("GOFLAGS", "-tags="+tag)
		if got := underlying(t, root); got != "map[string]string" {
			t.Fatalf("%s on: %s", tag, got)
		}
		t.Setenv("GOFLAGS", "")
		if got := underlying(t, root); got != "int" {
			t.Fatalf("%s off again: %s", tag, got)
		}
	}
}

func mustFail(t *testing.T, root, want string) {
	t.Helper()
	w, err := Load(root, func(rel string) bool { return strings.HasPrefix(rel, "internal/") })
	if err == nil {
		t.Fatalf("Load passed (%d packages); a lint that cannot analyse must fail", len(w.Pkgs))
	}
	if want != "" && !strings.Contains(err.Error(), want) {
		t.Fatalf("error %q lacks %q", err, want)
	}
}

func TestFailClosed(t *testing.T) {
	good := map[string]string{"d.go": "package dep\n\ntype Cache = map[string]string\n"}
	t.Run("invalid GOFLAGS", func(t *testing.T) {
		root := mod(t, good, useDep)
		t.Setenv("GOFLAGS", "-not-a-real-flag")
		mustFail(t, root, "")
	})
	t.Run("unusable GOCACHE", func(t *testing.T) {
		root := mod(t, good, useDep)
		t.Setenv("GOCACHE", "/dev/null")
		mustFail(t, root, "")
	})
	t.Run("dependency does not compile", func(t *testing.T) {
		root := mod(t, map[string]string{"d.go": "package dep\n\ntype Cache = map[string]string\n\nvar _ = undefinedName\n"}, useDep)
		mustFail(t, root, "")
	})
	t.Run("nonexistent package", func(t *testing.T) {
		mustFail(t, mod(t, good, "package svc\n\nimport _ \"example.com/dep/nope\"\n"), "")
	})
	t.Run("nonexistent third party without module", func(t *testing.T) {
		root := t.TempDir()
		write(t, root, "internal/svc/svc.go", "package svc\n\nimport _ \"example.org/nothing\"\n")
		mustFail(t, root, "")
	})
	t.Run("scanned package does not compile", func(t *testing.T) {
		mustFail(t, mod(t, good, useDep+"\nvar _ = undefinedName\n"), "undefinedName")
	})
	t.Run("unparseable", func(t *testing.T) {
		mustFail(t, mod(t, good, "package svc\n\nfunc {"), "unparseable")
	})
}

func TestCorruptExportData(t *testing.T) {
	root := mod(t, map[string]string{"d.go": "package dep\n\ntype Cache = int\n"}, useDep)
	bad := filepath.Join(t.TempDir(), "bad.a")
	write(t, filepath.Dir(bad), "bad.a", "not export data")
	orig := exportHook
	exportHook = func(m map[string]string) { m["example.com/dep"] = bad }
	defer func() { exportHook = orig }()
	mustFail(t, root, "")
}
