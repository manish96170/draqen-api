package merge

import (
	"fmt"
	"os"
	"path/filepath"
	"strings"
	"testing"
	"time"
)

func loadErr(t *testing.T, dir string) Problems {
	t.Helper()
	_, err := Load(dir)
	ps, _ := err.(Problems)
	return ps
}

func TestAliasBombsFailFast(t *testing.T) {
	var b strings.Builder
	b.WriteString("openapi: 3.1.0\nx-a0: &a0 [x, x, x, x, x, x, x, x, x]\n")
	for i := 1; i <= 9; i++ {
		fmt.Fprintf(&b, "x-a%d: &a%d [%s]\n", i, i, strings.TrimSuffix(strings.Repeat(fmt.Sprintf("*a%d, ", i-1), 9), ", "))
	}
	start := time.Now()
	_, err := Parse([]byte(b.String()))
	if err == nil || !strings.Contains(err.Error(), "too complex") || time.Since(start) > time.Second {
		t.Fatalf("billion laughs: %v in %s", err, time.Since(start))
	}
	for _, doc := range []string{"a: &a [*a]\n", "a: &a {b: *a}\n"} {
		if _, err := Parse([]byte(doc)); err == nil {
			t.Fatalf("self-referencing alias accepted: %q", doc)
		}
	}
	if _, err := Parse([]byte("a: &x {k: v}\nb: *x\nc: *x\n")); err != nil {
		t.Fatalf("small alias use rejected: %v", err)
	}
	if _, err := Parse([]byte(strings.Repeat("[", 5000) + strings.Repeat("]", 5000))); err == nil {
		t.Fatal("deep nesting accepted")
	}
}

func TestLoadReportsComplexCode(t *testing.T) {
	dir := write(t, map[string]string{"a.yaml": "a: &a [*a]\n"})
	if ps := loadErr(t, dir); len(ps) != 1 || ps[0].Code != CodeYAMLTooComplex {
		t.Fatalf("%v", ps)
	}
}

func TestSizeLimits(t *testing.T) {
	oldF, oldT := maxFileBytes, maxTotalBytes
	defer func() { maxFileBytes, maxTotalBytes = oldF, oldT }()
	maxFileBytes, maxTotalBytes = 1000, 1500
	big := "# " + strings.Repeat("x", 1200) + "\n" + mod("/x", "get", "getA", "")
	if ps := loadErr(t, write(t, map[string]string{"a.yaml": big})); len(ps) != 1 || ps[0].Code != CodeInputTooLarge {
		t.Fatalf("file limit: %v", ps)
	}
	maxFileBytes = 900
	files := map[string]string{"a.yaml": "k: v # " + strings.Repeat("x", 600) + "\n", "b.yaml": "k: v # " + strings.Repeat("y", 600) + "\n"}
	if ps := loadErr(t, write(t, files)); len(ps) != 1 || ps[0].Code != CodeInputTooLarge {
		t.Fatalf("total limit: %v", ps)
	}
}

func TestOnlyRegularFilesInsideTheDirectory(t *testing.T) {
	dir := write(t, map[string]string{"ok.yaml": mod("/x", "get", "getA", "")})
	outside := filepath.Join(t.TempDir(), "evil.yaml")
	if err := os.WriteFile(outside, []byte(mod("/y", "get", "getB", "")), 0o600); err != nil {
		t.Fatal(err)
	}
	if err := os.Symlink(outside, filepath.Join(dir, "evil.yaml")); err != nil {
		t.Skip("no symlinks")
	}
	if ps := loadErr(t, dir); len(ps) != 1 || ps[0].Code != CodeInputRejected {
		t.Fatalf("symlink out: %v", ps)
	}
	_ = os.Remove(filepath.Join(dir, "evil.yaml"))
	if err := os.Symlink("ok.yaml", filepath.Join(dir, "inside.yaml")); err != nil {
		t.Fatal(err)
	}
	if _, err := Load(dir); err != nil {
		t.Fatalf("symlink inside: %v", err)
	}
	_ = os.Remove(filepath.Join(dir, "inside.yaml"))
	if err := os.Mkdir(filepath.Join(dir, "dir.yaml"), 0o750); err != nil {
		t.Fatal(err)
	}
	if ps := loadErr(t, dir); len(ps) != 1 || ps[0].Code != CodeInputRejected {
		t.Fatalf("directory: %v", ps)
	}
}
