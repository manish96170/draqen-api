package main

import (
	"bytes"
	"os"
	"path/filepath"
	"strings"
	"testing"
)

func TestMain(m *testing.M) {
	protectedIDs = nil
	os.Exit(m.Run())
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
		os.WriteFile("testdata/catalog_gen.golden", got, 0o644)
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
	os.WriteFile(filepath.Join(dir, catalogFile), []byte("package permcat\n"), 0o644)
	if err := run(args, &bytes.Buffer{}); err == nil || !strings.Contains(err.Error(), "stale") {
		t.Fatalf("stale catalog file not detected: %v", err)
	}
	os.Remove(filepath.Join(dir, catalogFile))
	if err := run(args, &bytes.Buffer{}); err == nil || !strings.Contains(err.Error(), "missing") {
		t.Fatalf("missing catalog file not detected: %v", err)
	}
}

// Each missing or invalid column fails generation with file:line of the record.
func TestCatalogMissingColumns(t *testing.T) {
	txt := permText(t)
	first := `  - id: "access.request.create"`
	cases := map[string]string{
		"member types": strings.Replace(txt, `member_types: ["internal"]`, `member_types: []`, 1),
		"scopes":       strings.Replace(txt, `scopes: ["project", "team", "workspace"]`, `scopes: []`, 1),
		"plan":         strings.Replace(txt, `plan: "access_tools"`, `plan: "no_such_key"`, 1),
		"action":       strings.Replace(txt, first, `  - id: "thing.frobnicate"`, 1),
	}
	for name, src := range cases {
		dir := t.TempDir()
		os.WriteFile(filepath.Join(dir, "permissions.merged.yaml"), []byte(src), 0o644)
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
	for id, want := range map[string]string{
		"issue.read": "read", "comment.read.internal": "read", "issue.update": "write", "role.manage": "admin",
		"instance.health.read": "admin", "export.workspace": "admin", "field.<key>.view": "read",
	} {
		if got, ok := apiScope(id); !ok || got != want {
			t.Errorf("%s = %q %v, want %q", id, got, ok, want)
		}
	}
	if _, ok := apiScope("thing.frobnicate"); ok {
		t.Error("unclassified action accepted")
	}
}
