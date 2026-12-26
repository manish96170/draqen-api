package visibility

import (
	"os"
	"os/exec"
	"path/filepath"
	"strings"
	"testing"
)

// buildForge compiles one testdata/forge snippet as a package of another module path inside this module and returns the compiler output.
func buildForge(t *testing.T, name string) (string, error) {
	t.Helper()
	src, err := os.ReadFile(filepath.Join("testdata", "forge", name+".go.txt"))
	if err != nil {
		t.Fatal(err)
	}
	dir, err := os.MkdirTemp(".", "forgetmp")
	if err != nil {
		t.Fatal(err)
	}
	t.Cleanup(func() { _ = os.RemoveAll(dir) })
	if err := os.WriteFile(filepath.Join(dir, "f.go"), src, 0o600); err != nil {
		t.Fatal(err)
	}
	out, err := exec.Command("go", "build", "./"+dir).CombinedOutput()
	return string(out), err
}

func TestForgeryDoesNotCompile(t *testing.T) {
	if testing.Short() {
		t.Skip("invokes the go compiler")
	}
	for _, n := range []string{"field_literal", "deny_literal", "pred_literal", "pred_field", "fragment_as_predicate", "assign_field", "read_field"} {
		out, err := buildForge(t, n)
		if err == nil {
			t.Errorf("%s: a package outside visibility built a forged value", n)
		} else if !strings.Contains(out, "unknown field") && !strings.Contains(out, "undefined") && !strings.Contains(out, "cannot use") &&
			!strings.Contains(out, "unexported") && !strings.Contains(out, "has no field") {
			t.Errorf("%s: failed for another reason: %s", n, out)
		}
	}
	if out, err := buildForge(t, "good_read"); err != nil {
		t.Fatalf("the read-only API must compile: %s", out)
	}
}
