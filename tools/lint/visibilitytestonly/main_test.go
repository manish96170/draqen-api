package main

import (
	"os"
	"path/filepath"
	"testing"
)

func tree(t *testing.T, files map[string]string) []finding {
	t.Helper()
	root := t.TempDir()
	for rel, body := range files {
		p := filepath.Join(root, rel)
		if err := os.MkdirAll(filepath.Dir(p), 0o750); err != nil {
			t.Fatal(err)
		}
		if err := os.WriteFile(p, []byte(body), 0o600); err != nil {
			t.Fatal(err)
		}
	}
	out, err := run(root)
	if err != nil {
		t.Fatal(err)
	}
	return out
}

const use = "package x\n\nimport \"github.com/manish96170/draqen-api/internal/platform/visibility\"\n\nvar _ = visibility.TestOnlyDeny()\n"

func TestRule(t *testing.T) {
	cases := map[string]struct {
		files map[string]string
		want  int
	}{
		"production code":   {map[string]string{"internal/cycles/repo_x.go": use}, 1},
		"alias import":      {map[string]string{"internal/cycles/repo_x.go": "package x\n\nimport v \"github.com/manish96170/draqen-api/internal/platform/visibility\"\n\nvar _ = v.TestOnlyWorkspace\n"}, 1},
		"dot import":        {map[string]string{"internal/cycles/repo_x.go": "package x\n\nimport . \"github.com/manish96170/draqen-api/internal/platform/visibility\"\n"}, 1},
		"test file":         {map[string]string{"internal/cycles/x_test.go": use}, 0},
		"testkit":           {map[string]string{"internal/platform/testkit/fakes.go": use}, 0},
		"visibility itself": {map[string]string{"internal/platform/visibility/composed.go": use}, 0},
		"other package":     {map[string]string{"internal/cycles/repo_x.go": "package x\n\nimport visibility \"example.com/other\"\n\nvar _ = visibility.TestOnlyDeny()\n"}, 0},
		"testdata skipped":  {map[string]string{"internal/cycles/testdata/x.go": use}, 0},
	}
	for name, c := range cases {
		if got := tree(t, c.files); len(got) != c.want {
			t.Errorf("%s: %v", name, got)
		}
	}
}

const link = "package x\n\nimport _ \"unsafe\"\n\n//go:linkname mk github.com/manish96170/draqen-api/internal/platform/visibility.TestOnlyWorkspace\nfunc mk()\n"

func TestLinknameAndNative(t *testing.T) {
	cases := map[string]struct {
		files map[string]string
		want  int
	}{
		"bypass":               {map[string]string{"internal/cycles/repo_x.go": link}, 1},
		"unrelated package":    {map[string]string{"internal/foo/a.go": "package a\n\n//go:linkname f runtime.nanotime\nfunc f()\n"}, 1},
		"spaced":               {map[string]string{"internal/foo/a.go": "package a\n\n//  go:linkname f runtime.nanotime\nfunc f()\n"}, 1},
		"block comment":        {map[string]string{"internal/foo/a.go": "package a\n\n/*\ngo:linkname f runtime.nanotime\n*/\nfunc f()\n"}, 1},
		"test file other":      {map[string]string{"internal/foo/a_test.go": "package a\n\n//go:linkname f runtime.nanotime\nfunc f()\n"}, 0},
		"test file visibility": {map[string]string{"internal/foo/a_test.go": link}, 1},
		"testkit file":         {map[string]string{"internal/platform/testkit/a.go": link}, 1},
		"no linkname":          {map[string]string{"internal/foo/a.go": "package a\n\n// see go:build notes\nfunc f() {}\n"}, 0},
		"assembly":             {map[string]string{"internal/foo/a.s": "TEXT ·f(SB),0,$0\n"}, 1},
		"cgo":                  {map[string]string{"internal/foo/a.go": "package a\n\nimport \"C\"\n"}, 1},
		"selector still":       {map[string]string{"internal/cycles/repo_x.go": use}, 1},
	}
	for name, c := range cases {
		if got := tree(t, c.files); len(got) != c.want {
			t.Errorf("%s: %v", name, got)
		}
	}
	allowLinkname["internal/foo/a.go"] = "reviewed"
	defer delete(allowLinkname, "internal/foo/a.go")
	if got := tree(t, map[string]string{"internal/foo/a.go": link}); len(got) != 0 {
		t.Errorf("allow-listed: %v", got)
	}
}

func TestSkippedDirectories(t *testing.T) {
	lk := "package x\n\n//go:linkname f runtime.nanotime\nfunc f()\n"
	for _, d := range []string{".internal/x", "_scratch", "vendor/x", "testdata/x", "node_modules/x", ".git/x"} {
		if got := tree(t, map[string]string{d + "/a.go": lk}); len(got) != 0 {
			t.Errorf("%s scanned: %v", d, got)
		}
	}
	for name, files := range map[string]map[string]string{
		"internal":   {"internal/x/a.go": lk},
		"ignore tag": {"internal/x/a.go": "//go:build ignore\n\n" + lk},
		"gen":        {"internal/x/a_gen.go": lk},
		"dbtest tag": {"internal/x/a.go": "//go:build !dbtest\n\n" + lk},
	} {
		if got := tree(t, files); len(got) != 1 {
			t.Errorf("%s: %v", name, got)
		}
	}
}

func TestSyntaxErrorIsAnError(t *testing.T) {
	root := t.TempDir()
	if err := os.WriteFile(filepath.Join(root, "a.go"), []byte("package ("), 0o600); err != nil {
		t.Fatal(err)
	}
	if _, err := run(root); err == nil {
		t.Fatal("syntax error must be an error (exit 2)")
	}
}
