//go:build dbtest

package db_test

import (
	"io/fs"
	"os"
	"path/filepath"
	"regexp"
	"runtime"
	"strings"
	"testing"
)

// Any PostgreSQL URL naming a Neon host, with or without userinfo.
var neonConnString = regexp.MustCompile(`(?i)postgres(ql)?://[^\s"'<>]*neon\.tech`)

// scanNeonConnStrings walks root and reports every non-test file carrying a Neon connection string. A directory or file that cannot be
// read is an error, never a clean result. Test files hold the synthetic fixtures and are excluded; VCS and vendored trees are skipped.
func scanNeonConnStrings(root string) (hits []string, err error) {
	err = filepath.WalkDir(root, func(path string, e fs.DirEntry, werr error) error {
		if werr != nil {
			return werr
		}
		if e.IsDir() {
			if n := e.Name(); n == ".git" || n == "node_modules" || n == "vendor" {
				return filepath.SkipDir
			}
			return nil
		}
		if strings.HasSuffix(path, "_test.go") {
			return nil
		}
		b, rerr := os.ReadFile(path)
		if rerr != nil {
			return rerr
		}
		if neonConnString.Match(b) {
			rel, _ := filepath.Rel(root, path)
			hits = append(hits, rel)
		}
		return nil
	})
	return hits, err
}

// The opt-in smoke stays OFF: the reviewed endpoint list has no id and no non-test file in the repository carries a Neon connection string.
func TestNeonSmokeStaysOff(t *testing.T) {
	root := "../../.."
	allow, err := os.ReadFile(filepath.Join(root, "deploy/neon/spikes_endpoints.txt"))
	if err != nil {
		t.Fatal(err)
	}
	for _, l := range strings.Split(string(allow), "\n") {
		if l = strings.TrimSpace(l); l != "" && !strings.HasPrefix(l, "#") {
			t.Fatal("deploy/neon/spikes_endpoints.txt lists an endpoint: the owner enables the smoke by changing this test in the same review")
		}
	}
	hits, err := scanNeonConnStrings(root)
	if err != nil {
		t.Fatalf("scan incomplete: %v", err)
	}
	for _, h := range hits {
		t.Errorf("%s carries a Neon connection string", h)
	}
}

func TestNeonScanFindsAndFailsClosed(t *testing.T) {
	put := func(root, rel, body string) {
		p := filepath.Join(root, rel)
		if err := os.MkdirAll(filepath.Dir(p), 0o755); err != nil {
			t.Fatal(err)
		}
		if err := os.WriteFile(p, []byte(body), 0o644); err != nil {
			t.Fatal(err)
		}
	}
	for name, body := range map[string]string{
		"deploy/a.conf": "postgres://ep-fake-pooler.example.neon.tech/db", // no userinfo
		"config/b.conf": "url=postgresql://fake:dummy@ep-fake.region.neon.tech/db",
		"c/d.sql":       "'POSTGRES://fake@EP-FAKE.NEON.TECH/db'",
	} {
		root := t.TempDir()
		put(root, name, body)
		if hits, err := scanNeonConnStrings(root); err != nil || len(hits) != 1 {
			t.Errorf("%s: hits=%v err=%v, want one hit", name, hits, err)
		}
	}
	root := t.TempDir()
	put(root, "x/fixture_test.go", "postgres://fake:dummy@ep-fake.neon.tech/db")
	put(root, "x/readme.txt", "no secrets here")
	if hits, err := scanNeonConnStrings(root); err != nil || len(hits) != 0 {
		t.Errorf("clean tree: hits=%v err=%v", hits, err)
	}
	if runtime.GOOS == "windows" || os.Geteuid() == 0 {
		return
	}
	for _, rel := range []string{"private/f.conf", "f.conf"} {
		root := t.TempDir()
		put(root, rel, "postgres://fake:dummy@ep-fake.neon.tech/db")
		target := filepath.Join(root, filepath.Dir(rel))
		if rel == "f.conf" {
			target = filepath.Join(root, rel)
		}
		if err := os.Chmod(target, 0); err != nil {
			t.Fatal(err)
		}
		_, err := scanNeonConnStrings(root)
		_ = os.Chmod(target, 0o700)
		if err == nil {
			t.Errorf("%s unreadable: scan reported clean instead of failing", rel)
		}
	}
}
