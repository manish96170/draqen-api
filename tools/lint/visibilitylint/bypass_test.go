package main

import (
	"os"
	"path/filepath"
	"strings"
	"testing"
)

const regYAML = "version: 1\nentities:\n  - {entity: issue, atom: issue.read, tables: [issues]}\n"

func fixture(t *testing.T, files map[string]string, require bool) ([]string, error) {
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
	return run(root, reg, require)
}

func TestM03SQLCQueryWithoutPredicate(t *testing.T) {
	files := map[string]string{reg: regYAML, "db/queries/issues/list.sql": "-- name: ListIssues :many\nSELECT * FROM issues WHERE workspace_id = $1;\n"}
	got, err := fixture(t, files, true)
	if err != nil || len(got) != 1 || !strings.Contains(got[0], "db/queries/issues/list.sql:1") {
		t.Fatalf("unprotected sqlc read not flagged: err=%v %q", err, got)
	}
}

func TestM03SQLCProtectedOrExempt(t *testing.T) {
	files := map[string]string{reg: regYAML, "db/queries/issues/list.sql": "-- name: ListIssues :many\nWITH v AS (SELECT id FROM visible_issues($1)) SELECT i.* FROM issues i JOIN v USING (id);\n\n" +
		"-- name: AllIssues :many\n-- visibility:exempt system job\nSELECT id FROM issues;\n\n-- name: Teams :many\nSELECT * FROM teams;\n"}
	if got, err := fixture(t, files, true); err != nil || len(got) != 0 {
		t.Fatalf("err=%v %q", err, got)
	}
}

const repo = "internal/issues/repo_x.go"

func TestM04UnrelatedCompose(t *testing.T) {
	src := "package issues\nfunc List(x X, q Q) {\n\tx.Compose()\n\tq.Query(\"SELECT * FROM issues\")\n}\n"
	got, _ := fixture(t, map[string]string{reg: regYAML, repo: src}, true)
	if len(got) != 1 {
		t.Fatalf("unrelated Compose suppressed the finding: %q", got)
	}
}

func TestM04DiscardedCompose(t *testing.T) {
	src := "package issues\nfunc List(c visibility.Composer, q Q) {\n\t_, _ = c.Compose(ctx, q, req)\n\tq.Query(\"SELECT * FROM issues\")\n}\n"
	got, _ := fixture(t, map[string]string{reg: regYAML, repo: src}, true)
	if len(got) != 1 {
		t.Fatalf("discarded Compose result suppressed the finding: %q", got)
	}
}

func TestM04ComposedResultUsed(t *testing.T) {
	src := "package issues\nfunc List(c visibility.Composer, q Q) {\n\tv, _ := c.Compose(ctx, q, req)\n\tq.Query(\"SELECT * FROM issues WHERE \" + v.Where)\n}\n"
	if got, _ := fixture(t, map[string]string{reg: regYAML, repo: src}, true); len(got) != 0 {
		t.Fatalf("%q", got)
	}
}

func TestM14EmptyRegistry(t *testing.T) {
	if _, err := fixture(t, map[string]string{reg: "version: 1\nentities: []\n"}, true); err == nil {
		t.Fatal("an empty registry must be an error")
	}
}

func TestM14RenamedRegistry(t *testing.T) {
	if _, err := fixture(t, map[string]string{"internal/platform/visibility/entity.yaml": regYAML}, true); err == nil {
		t.Fatal("a missing registry must be an error with -require-registry")
	}
}
