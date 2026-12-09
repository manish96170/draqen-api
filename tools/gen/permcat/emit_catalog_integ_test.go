package main

import (
	"bytes"
	"encoding/json"
	"fmt"
	"os"
	"os/exec"
	"path/filepath"
	"strings"
	"testing"
)

// runGenerated generates the registry into a temp directory, then compiles it as a throwaway package of this module through
// `go test -overlay` (nested vet is off because vet chdirs into the package directory, which only exists virtually; the same emitter's committed
// output, internal/gen/permcat, is covered by go vet ./...), so the real authz engine is exercised against the generated Catalog. Nothing is written into the source tree:
// the overlay maps the temp files to virtual paths under internal/gen/.
func runGenerated(t *testing.T, catalog, allowed string, wantCount string) {
	t.Helper()
	if _, err := exec.LookPath("go"); err != nil {
		t.Skip("go tool not available")
	}
	name := "permcattmp" + strings.ReplaceAll(filepath.Base(t.TempDir()), "_", "")
	root, err := filepath.Abs(filepath.Join("..", "..", ".."))
	if err != nil {
		t.Fatal(err)
	}
	dir := t.TempDir()
	var so bytes.Buffer
	if err := run([]string{"-catalog", catalog, "-no-verify", "-out", filepath.Join(dir, "atoms_gen.go")}, &so); err != nil {
		t.Fatal(err)
	}
	if !strings.Contains(so.String(), wantCount) {
		t.Fatalf("counts line %q lacks %q", so.String(), wantCount)
	}
	for _, f := range []string{"atoms_gen.go", catalogFile} {
		b, _ := os.ReadFile(filepath.Join(dir, f))
		_ = os.WriteFile(filepath.Join(dir, f), bytes.ReplaceAll(b, []byte("package permcat"), []byte("package "+name)), 0o644)
	}
	tpl, _ := os.ReadFile("testdata/catalog_integ.go.txt")
	tpl = bytes.ReplaceAll(tpl, []byte("PKGNAME"), []byte(name))
	tpl = bytes.ReplaceAll(tpl, []byte("ALLOWED"), []byte(allowed))
	_ = os.WriteFile(filepath.Join(dir, "gen_test.go"), tpl, 0o644)
	replace := map[string]string{}
	for _, f := range []string{"atoms_gen.go", catalogFile, "gen_test.go"} {
		replace[filepath.Join(root, "internal", "gen", name, f)] = filepath.Join(dir, f)
	}
	ov, _ := json.Marshal(map[string]any{"Replace": replace})
	ovFile := filepath.Join(t.TempDir(), "overlay.json")
	if err := os.WriteFile(ovFile, ov, 0o644); err != nil {
		t.Fatal(err)
	}
	bin := filepath.Join(dir, "gen.test")
	build := exec.Command("go", "test", "-c", "-vet=off", "-overlay", ovFile, "-o", bin, "./internal/gen/"+name)
	build.Dir = root
	if out, err := build.CombinedOutput(); err != nil {
		t.Fatalf("generated package failed to compile: %v\n%s", err, out)
	}
	cmd := exec.Command(bin, "-test.count=1")
	cmd.Dir = dir
	if out, err := cmd.CombinedOutput(); err != nil {
		t.Fatalf("generated package tests failed: %v\n%s", err, out)
	}
}

func TestEngineOnGeneratedFixture(t *testing.T) {
	runGenerated(t, "testdata", `[]string{"access.request.create"}`, "6 atoms")
}

// The real catalogue (docs checkout) must give one Info row per atom of the catalogue snapshot and a complete Info row for each; skipped when the docs are not present.
func TestEngineOnRealCatalogue(t *testing.T) {
	dir := os.Getenv("DRAQEN_CATALOGS")
	if dir == "" {
		t.Skip("set DRAQEN_CATALOGS to the docs/catalogs directory")
	}
	protectedIDs, requiredGates, conditionalGates = defaultProtected, defaultGates, defaultConditional
	defer func() { protectedIDs, requiredGates, conditionalGates = nil, nil, nil }()
	file := filepath.Join(dir, "permissions.merged.yaml")
	src, err := os.ReadFile(file)
	if err != nil {
		t.Fatal(err)
	}
	cat, err := parse(file, src)
	if err != nil {
		t.Fatal(err)
	}
	runGenerated(t, dir, `[]string{"issue.read"}`, fmt.Sprintf("%d atoms", len(cat.Atoms)))
}

// On the real catalogue the security-sensitive atoms must not be reachable by write-scoped keys, and the personal ones must be.
func TestRealCatalogueScopes(t *testing.T) {
	dir := os.Getenv("DRAQEN_CATALOGS")
	if dir == "" {
		t.Skip("set DRAQEN_CATALOGS to the docs/catalogs directory")
	}
	file := filepath.Join(dir, "permissions.merged.yaml")
	src, _ := os.ReadFile(file)
	cat, err := parse(file, src)
	if err != nil {
		t.Fatal(err)
	}
	want := map[string]string{"role.publish": "admin", "security.level.override": "admin", "webhook.internal.enable": "admin",
		"member.role.assign": "admin", "role.import_export": "admin", "oauth_app.approve": "admin", "rule.limit.raise": "admin",
		"gate.override": "admin", "workspace.settings.lock": "admin", "me.drafts.manage": "write", "search.use": "read"}
	for _, a := range cat.Atoms {
		if w, ok := want[a.ID]; ok {
			if got := apiScope(a); got != w {
				t.Errorf("%s scope %s, want %s", a.ID, got, w)
			}
			delete(want, a.ID)
		}
		if a.Audit == "security" && apiScope(a) == "write" {
			t.Errorf("security-audited %s derived write", a.ID)
		}
	}
	for id := range want {
		t.Errorf("atom %s not in catalogue", id)
	}
}
