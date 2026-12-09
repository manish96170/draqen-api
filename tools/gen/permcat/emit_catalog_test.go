package main

import (
	"bytes"
	"os"
	"path/filepath"
	"strings"
	"testing"

	"github.com/manish96170/draqen-api/tools/internal/treeguard"
)

func TestMain(m *testing.M) {
	protectedIDs, requiredGates, conditionalGates = nil, nil, nil
	treeguard.Main(m, "../../..")
}

func genDir(t *testing.T, catalog string) (string, error) {
	t.Helper()
	dir := t.TempDir()
	return dir, run([]string{"-catalog", catalog, "-no-verify", "-out", filepath.Join(dir, "atoms_gen.go")}, &bytes.Buffer{})
}

func TestCatalogGolden(t *testing.T) {
	dir, err := genDir(t, "testdata")
	if err != nil {
		t.Fatal(err)
	}
	got, _ := os.ReadFile(filepath.Join(dir, catalogFile))
	if update {
		_ = os.WriteFile("testdata/catalog_gen.golden", got, 0o644)
	}
	want, _ := os.ReadFile("testdata/catalog_gen.golden")
	if !bytes.Equal(got, want) {
		t.Fatalf("catalog output differs from golden:\n%s", got)
	}
	dir2, _ := genDir(t, "testdata")
	again, _ := os.ReadFile(filepath.Join(dir2, catalogFile))
	if !bytes.Equal(got, again) {
		t.Fatal("two runs differ")
	}
}

func TestCatalogCheckCoversBothFiles(t *testing.T) {
	dir, _ := genDir(t, "testdata")
	args := []string{"-catalog", "testdata", "-no-verify", "-out", filepath.Join(dir, "atoms_gen.go"), "-check"}
	if err := run(args, &bytes.Buffer{}); err != nil {
		t.Fatal(err)
	}
	_ = os.WriteFile(filepath.Join(dir, catalogFile), []byte("package permcat\n"), 0o644)
	if err := run(args, &bytes.Buffer{}); err == nil || !strings.Contains(err.Error(), "stale") {
		t.Fatalf("stale catalog file not detected: %v", err)
	}
	_ = os.Remove(filepath.Join(dir, catalogFile))
	if err := run(args, &bytes.Buffer{}); err == nil || !strings.Contains(err.Error(), "missing") {
		t.Fatalf("missing catalog file not detected: %v", err)
	}
}

// Each missing or invalid column fails generation with file:line of the record.
func TestCatalogMissingColumns(t *testing.T) {
	txt := permText(t)
	cases := map[string]string{
		"member types": strings.Replace(txt, `member_types: ["internal"]`, `member_types: []`, 1),
		"scopes":       strings.Replace(txt, `scopes: ["project", "team", "workspace"]`, `scopes: []`, 1),
		"plan":         strings.Replace(txt, `plan: "access_tools"`, `plan: "no_such_key"`, 1),
	}
	for name, src := range cases {
		dir := t.TempDir()
		_ = os.WriteFile(filepath.Join(dir, "permissions.merged.yaml"), []byte(src), 0o644)
		_, err := genDir(t, dir)
		if err == nil || !strings.Contains(err.Error(), "permissions.merged.yaml:") {
			t.Errorf("%s: want file:line error, got %v", name, err)
		}
	}
}

func TestProtectedMustExist(t *testing.T) {
	protectedIDs = []string{"role.manage"}
	defer func() { protectedIDs = nil }()
	if _, err := genDir(t, "testdata"); err == nil || !strings.Contains(err.Error(), "role.manage") {
		t.Fatalf("missing protected atom accepted: %v", err)
	}
}

func TestAPIScopeFailClosed(t *testing.T) {
	for _, c := range []struct {
		a    Atom
		want string
	}{
		{Atom{ID: "issue.read"}, "read"}, {Atom{ID: "comment.read.internal"}, "read"}, {Atom{ID: "issue.update"}, "write"},
		{Atom{ID: "role.manage"}, "admin"}, {Atom{ID: "instance.health.read"}, "admin"}, {Atom{ID: "export.workspace"}, "admin"},
		{Atom{ID: "field.<key>.view"}, "read"}, {Atom{ID: "thing.frobnicate"}, "admin"},
		{Atom{ID: "role.publish", Audit: "security"}, "admin"}, {Atom{ID: "security.level.override"}, "admin"},
		{Atom{ID: "webhook.internal.enable", Audit: "security"}, "admin"}, {Atom{ID: "member.role.assign", Audit: "security"}, "admin"},
		{Atom{ID: "x.y.create", Audit: "security"}, "admin"}, {Atom{ID: "x.y.create", Audit: "log"}, "write"},
		{Atom{ID: "x.y.read", Audit: "security"}, "read"}, {Atom{ID: "me.drafts.manage"}, "write"}, {Atom{ID: "search.use"}, "read"},
		{Atom{ID: "a.b.read", Instance: true}, "admin"},
	} {
		if got := apiScope(c.a); got != c.want {
			t.Errorf("%s = %q, want %q", c.a.ID, got, c.want)
		}
	}
}

func mutate(t *testing.T, from, to string) error {
	t.Helper()
	dir := t.TempDir()
	_ = os.WriteFile(filepath.Join(dir, "permissions.merged.yaml"), []byte(strings.Replace(permText(t), from, to, 1)), 0o644)
	_, err := genDir(t, dir)
	return err
}

// Omitting the instance flag of an instance-scoped atom, or setting it on a non-instance atom, fails generation (review B03).
func TestInstanceFlagMustMatchScopes(t *testing.T) {
	txt := permText(t)
	if !strings.Contains(txt, `scopes: ["workspace"]`) {
		t.Skip("fixture has no workspace-only atom")
	}
	if err := mutate(t, `scopes: ["workspace"]`, `scopes: ["workspace"]
    instance: true`); err == nil || !strings.Contains(err.Error(), "instance") {
		t.Fatalf("instance flag without instance scope accepted: %v", err)
	}
	if err := mutate(t, `scopes: ["workspace"]`, `scopes: ["instance"]`); err == nil || !strings.Contains(err.Error(), "instance") {
		t.Fatalf("instance scope without instance flag accepted: %v", err)
	}
}

// A required setting gate that is omitted from the catalogue fails generation (review B04).
func TestRequiredGateMustBePresent(t *testing.T) {
	requiredGates = map[string]string{"access.request.create": "x.gate"}
	defer func() { requiredGates = nil }()
	if _, err := genDir(t, "testdata"); err == nil || !strings.Contains(err.Error(), "x.gate") {
		t.Fatalf("omitted gate accepted: %v", err)
	}
	requiredGates = map[string]string{"no.such.atom": "x.gate"}
	if _, err := genDir(t, "testdata"); err == nil || !strings.Contains(err.Error(), "no.such.atom") {
		t.Fatalf("missing gated atom accepted: %v", err)
	}
}

// -out naming the catalog file would make both outputs one path (review M03).
func TestOutCollision(t *testing.T) {
	dir := t.TempDir()
	err := run([]string{"-catalog", "testdata", "-no-verify", "-out", filepath.Join(dir, catalogFile)}, &bytes.Buffer{})
	if err == nil || !strings.Contains(err.Error(), "collides") {
		t.Fatalf("collision accepted: %v", err)
	}
	if _, e := os.Stat(filepath.Join(dir, catalogFile)); e == nil {
		t.Fatal("file written despite collision")
	}
}
