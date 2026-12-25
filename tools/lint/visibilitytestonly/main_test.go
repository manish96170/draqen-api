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
