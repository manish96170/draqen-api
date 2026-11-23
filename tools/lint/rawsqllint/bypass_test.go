package main

import (
	"os"
	"path/filepath"
	"testing"
)

func fixture(t *testing.T, files map[string]string) []string {
	t.Helper()
	root := t.TempDir()
	for rel, src := range files {
		p := filepath.Join(root, rel)
		if err := os.MkdirAll(filepath.Dir(p), 0o755); err != nil {
			t.Fatal(err)
		}
		if err := os.WriteFile(p, []byte(src), 0o644); err != nil {
			t.Fatal(err)
		}
	}
	out, err := run(root, "tools/lint/lint.allow")
	if err != nil {
		t.Fatal(err)
	}
	var s []string
	for _, f := range out {
		s = append(s, f.String())
	}
	return s
}

const f = "internal/issues/repo_x.go"

func TestM05VariableSQL(t *testing.T) {
	src := "package issues\nfunc f(q Q, input string) {\n\tsql := \"SELECT * FROM issues WHERE name = \" + input\n\tq.Query(ctx, sql)\n}\n"
	if got := fixture(t, map[string]string{f: src}); len(got) != 1 {
		t.Fatalf("SQL passed via a variable not flagged: %q", got)
	}
}

func TestM05PlatformTenantSQL(t *testing.T) {
	src := "package jobs\nfunc f(q Q) { q.Query(ctx, \"SELECT id FROM issues\") }\n"
	if got := fixture(t, map[string]string{"internal/platform/jobs/x.go": src}); len(got) != 1 {
		t.Fatalf("inline SQL in a platform package not flagged: %q", got)
	}
}

func TestM05SplitGUC(t *testing.T) {
	src := "package issues\nvar g = \"app.work\" + \"space_id\"\n"
	if got := fixture(t, map[string]string{f: src}); len(got) != 1 {
		t.Fatalf("split GUC literal not flagged: %q", got)
	}
}

func TestM05UnrelatedQuery(t *testing.T) {
	src := "package issues\nfunc f(c Cache) { c.Query(\"cache-key\") }\n"
	if got := fixture(t, map[string]string{f: src}); len(got) != 0 {
		t.Fatalf("non-SQL string flagged: %q", got)
	}
}
