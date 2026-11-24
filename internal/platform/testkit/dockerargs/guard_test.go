package dockerargs

import (
	"io/fs"
	"os"
	"path/filepath"
	"regexp"
	"strings"
	"testing"
)

// The guard patterns are built from pieces so this file does not match itself.
var (
	runRe = regexp.MustCompile(`"run",\s*"-d"`)
	rmRe  = regexp.MustCompile(`docker"?,?\s*"?rm"?,?\s*"?(-f\b|--force\b)`)
)

func repoRoot(t *testing.T) string {
	t.Helper()
	d, _ := os.Getwd()
	for ; d != filepath.Dir(d); d = filepath.Dir(d) {
		if _, err := os.Stat(filepath.Join(d, "go.mod")); err == nil {
			return d
		}
	}
	t.Fatal("go.mod not found")
	return ""
}

// A Postgres `docker run` outside the shared helper leaks one anonymous volume per container; `docker rm -f` without -v leaks it too.
func TestNoPostgresDockerRunWithoutSharedHelperAndNoRmWithoutVolumes(t *testing.T) {
	root := repoRoot(t)
	_ = filepath.WalkDir(root, func(p string, d fs.DirEntry, err error) error {
		if err != nil || d.IsDir() && (d.Name() == ".git" || d.Name() == "node_modules") {
			if err == nil {
				return fs.SkipDir
			}
			return nil
		}
		if d.IsDir() || !strings.HasSuffix(p, ".go") || filepath.Base(p) == "guard_test.go" {
			return nil
		}
		b, rerr := os.ReadFile(p)
		if rerr != nil {
			t.Errorf("%s: unreadable, guard fails closed: %v", p, rerr)
			return nil
		}
		s := string(b)
		rel, _ := filepath.Rel(root, p)
		for _, m := range runRe.FindAllStringIndex(s, -1) {
			win := s[m[0]:min(len(s), m[0]+700)]
			if (strings.Contains(win, "postgres:") || strings.Contains(win, "pgImage")) && !strings.Contains(win, "--tmpfs\", dockerargs.DataDir") && !strings.Contains(win, "--tmpfs\", DataDir") && !strings.Contains(win, "--tmpfs "+DataDir) {
				t.Errorf("%s: postgres docker run must use dockerargs.PGRun (tmpfs data dir)", rel)
			}
		}
		if rmRe.MatchString(s) {
			t.Errorf("%s: use docker rm -fv so anonymous volumes are removed with the container", rel)
		}
		return nil
	})
}
