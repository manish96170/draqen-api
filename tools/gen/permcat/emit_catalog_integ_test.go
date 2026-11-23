package main

import (
	"bytes"
	"os"
	"os/exec"
	"path/filepath"
	"strings"
	"testing"
)

// runGenerated generates the registry into a throwaway package of this module, copies the template test in and runs it, so the real
// authz engine is exercised against the generated Catalog. The package is removed afterwards.
func runGenerated(t *testing.T, catalog, allowed string, wantCount string) {
	t.Helper()
	if _, err := exec.LookPath("go"); err != nil {
		t.Skip("go tool not available")
	}
	name := "permcattmp" + strings.ReplaceAll(filepath.Base(t.TempDir()), "_", "")
	dir := filepath.Join("..", "..", "..", "internal", "gen", name)
	if err := os.MkdirAll(dir, 0o755); err != nil {
		t.Fatal(err)
	}
	t.Cleanup(func() { os.RemoveAll(dir) })
	var so bytes.Buffer
	if err := run([]string{"-catalog", catalog, "-no-verify", "-out", filepath.Join(dir, "atoms_gen.go")}, &so); err != nil {
		t.Fatal(err)
	}
	if !strings.Contains(so.String(), wantCount) {
		t.Fatalf("counts line %q lacks %q", so.String(), wantCount)
	}
	for _, f := range []string{"atoms_gen.go", catalogFile} {
		b, _ := os.ReadFile(filepath.Join(dir, f))
		os.WriteFile(filepath.Join(dir, f), bytes.ReplaceAll(b, []byte("package permcat"), []byte("package "+name)), 0o644)
	}
	tpl, _ := os.ReadFile("testdata/catalog_integ.go.txt")
	tpl = bytes.ReplaceAll(tpl, []byte("PKGNAME"), []byte(name))
	tpl = bytes.ReplaceAll(tpl, []byte("ALLOWED"), []byte(allowed))
	os.WriteFile(filepath.Join(dir, "gen_test.go"), tpl, 0o644)
	cmd := exec.Command("go", "test", "-count=1", "./internal/gen/"+name)
	cmd.Dir = filepath.Join("..", "..", "..")
	if out, err := cmd.CombinedOutput(); err != nil {
		t.Fatalf("generated package tests failed: %v\n%s", err, out)
	}
}

func TestEngineOnGeneratedFixture(t *testing.T) {
	runGenerated(t, "testdata", `[]string{"access.request.create"}`, "6 atoms")
}

// The real catalogue (docs checkout) must give 438 atoms and a complete Info row for each; skipped when the docs are not present.
func TestEngineOnRealCatalogue(t *testing.T) {
	dir := os.Getenv("DRAQEN_CATALOGS")
	if dir == "" {
		t.Skip("set DRAQEN_CATALOGS to the docs/catalogs directory")
	}
	protectedIDs = defaultProtected
	defer func() { protectedIDs = nil }()
	runGenerated(t, dir, `[]string{"issue.read"}`, "438 atoms")
}
