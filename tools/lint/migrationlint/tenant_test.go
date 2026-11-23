package main

import (
	"os"
	"os/exec"
	"path/filepath"
	"strings"
	"testing"
)

const goodParent = `CREATE TABLE parents (
  id uuid PRIMARY KEY,
  workspace_id uuid NOT NULL REFERENCES workspaces (id),
  UNIQUE (workspace_id, id)
);
ALTER TABLE parents ENABLE ROW LEVEL SECURITY;
ALTER TABLE parents FORCE ROW LEVEL SECURITY;
CREATE POLICY tenant ON parents USING (workspace_id = nullif(current_setting('app.workspace_id', true), '')::uuid);
`

func tenant(t *testing.T, sql string) string {
	t.Helper()
	return rules(lintTree(t, map[string]string{"m/20260301000000_p.sql": "CREATE TABLE workspaces (id uuid PRIMARY KEY);\n" + sql}))
}

func TestTenantTableRules(t *testing.T) {
	child := func(fk string) string {
		return goodParent + "CREATE TABLE kids (id uuid PRIMARY KEY, workspace_id uuid NOT NULL, parent_id uuid, UNIQUE (workspace_id, id), " + fk + ");\n" +
			"ALTER TABLE kids ENABLE ROW LEVEL SECURITY; ALTER TABLE kids FORCE ROW LEVEL SECURITY;\nCREATE POLICY t ON kids USING (workspace_id = nullif(current_setting('app.workspace_id', true), '')::uuid);\n"
	}
	cases := []struct{ name, sql, want string }{
		{"compliant parent", goodParent, ""},
		{"compliant child", child("FOREIGN KEY (workspace_id, parent_id) REFERENCES parents (workspace_id, id)"), ""},
		{"child with single column fk", child("FOREIGN KEY (parent_id) REFERENCES parents (id)"), "tenant-fk"},
		{"child with inline references", strings.Replace(child("CHECK (true)"), "parent_id uuid,", "parent_id uuid REFERENCES parents (id),", 1), "tenant-fk"},
		{"inline references without column list", strings.Replace(child("CHECK (true)"), "parent_id uuid,", "parent_id uuid REFERENCES parents,", 1), "tenant-fk"},
		{"fk to unknown table", child("FOREIGN KEY (parent_id) REFERENCES ghosts (id)"), "tenant-fk"},
		{"fk added by alter", child("CHECK (true)") + "ALTER TABLE kids ADD CONSTRAINT k FOREIGN KEY (parent_id) REFERENCES parents (id);", "tenant-fk"},
		{"no rls", strings.Replace(goodParent, "ALTER TABLE parents ENABLE ROW LEVEL SECURITY;\n", "", 1), "tenant-rls"},
		{"no force", strings.Replace(goodParent, "ALTER TABLE parents FORCE ROW LEVEL SECURITY;\n", "", 1), "tenant-force"},
		{"no policy", goodParent[:strings.Index(goodParent, "CREATE POLICY")], "tenant-policy"},
		{"policy using true", strings.Replace(goodParent, "workspace_id = nullif(current_setting('app.workspace_id', true), '')::uuid", "true", 1), "tenant-policy,tenant-policy-form"},
		{"no unique", strings.Replace(goodParent, "  UNIQUE (workspace_id, id)\n", "  CHECK (true)\n", 1), "tenant-unique"},
		{"no unique but index", strings.Replace(goodParent, "  UNIQUE (workspace_id, id)\n", "  CHECK (true)\n", 1) + "CREATE UNIQUE INDEX u ON parents (workspace_id, id);", ""},
		{"partial unique index does not count", strings.Replace(goodParent, "  UNIQUE (workspace_id, id)\n", "  CHECK (true)\n", 1) + "CREATE UNIQUE INDEX u ON parents (workspace_id, id) WHERE id IS NOT NULL;", "tenant-unique"},
		{"quoted workspace_id column", "CREATE TABLE q (id uuid, \"workspace_id\" uuid);", "tenant-force,tenant-policy,tenant-rls,tenant-unique"},
		{"upper case workspace_id column", "CREATE TABLE q (id uuid, WORKSPACE_ID uuid);", "tenant-force,tenant-policy,tenant-rls,tenant-unique"},
		{"column added later", "CREATE TABLE q (id uuid);\nALTER TABLE q ADD COLUMN IF NOT EXISTS workspace_id uuid;", "tenant-force,tenant-policy,tenant-rls,tenant-unique"},
		{"schema qualified table", "CREATE TABLE public.q (id uuid, workspace_id uuid);\nALTER TABLE q ENABLE ROW LEVEL SECURITY;", "tenant-force,tenant-policy,tenant-unique"},
		{"like hides columns", "CREATE TABLE q (LIKE parents INCLUDING ALL);", "tenant-unknown"},
		{"non tenant table", "CREATE TABLE plans (id uuid PRIMARY KEY, name text);", ""},
		{"partitioned with the partition key in the pair unique", partTable("UNIQUE (workspace_id, id, created_at)"), ""},
		{"partitioned with the key in another order", partTable("UNIQUE (created_at, id, workspace_id)"), ""},
		{"partitioned with another third column", partTable("UNIQUE (workspace_id, id, kind)"), "tenant-unique"},
		{"partitioned with a fourth column", partTable("UNIQUE (workspace_id, id, created_at, kind)"), "tenant-unique"},
		{"partitioned with the bare pair", partTable("UNIQUE (workspace_id, id)"), ""},
		{"partitioned without id", partTable("UNIQUE (workspace_id, created_at)"), "tenant-unique"},
		{"unpartitioned with the partition key style triple", strings.Replace(partTable("UNIQUE (workspace_id, id, created_at)"), " PARTITION BY RANGE (created_at)", "", 1), "tenant-unique"},
		{"partitioned unregistered", "CREATE TABLE logs (id uuid, created_at timestamptz) PARTITION BY RANGE (created_at);", "partition-registry"},
		{"partitioned registered", "CREATE TABLE logs (id uuid, created_at timestamptz) PARTITION BY RANGE (created_at);\nINSERT INTO partition_registry (table_name) VALUES ('logs');", ""},
	}
	for _, c := range cases {
		if got := tenant(t, c.sql); got != c.want {
			t.Errorf("%s: got %q, want %q", c.name, got, c.want)
		}
	}
}

func TestRepoClean(t *testing.T) {
	out, err := run("../../..", "")
	if err != nil || len(out) != 0 {
		t.Fatalf("%v %v", err, out)
	}
}

func TestMergedFileRulesAgainstGit(t *testing.T) {
	if _, err := exec.LookPath("git"); err != nil {
		t.Skip("git not available")
	}
	root := t.TempDir()
	sh := func(args ...string) {
		t.Helper()
		cmd := exec.Command("git", append([]string{"-C", root, "-c", "user.name=t", "-c", "user.email=t@example.invalid", "-c", "commit.gpgsign=false"}, args...)...)
		if out, err := cmd.CombinedOutput(); err != nil {
			t.Fatalf("git %v: %s", args, out)
		}
	}
	put := func(p, c string) {
		full := filepath.Join(root, "db", "migrations", p)
		_ = os.MkdirAll(filepath.Dir(full), 0o750)
		if err := os.WriteFile(full, []byte(c), 0o600); err != nil {
			t.Fatal(err)
		}
	}
	file := func(v string) string { return "-- +module: m\n-- +phase: expand\n-- +goose Up\nSELECT " + v + ";\n" }
	put("modules.yaml", modulesYAML)
	put("m/20260301000000_a.sql", file("1"))
	put("m/20260302000000_b.sql", file("2"))
	sh("init", "-q", "-b", "main")
	sh("add", ".")
	sh("commit", "-q", "-m", "base")
	put("m/20260303000000_new.sql", file("3"))
	if out, err := run(root, "main"); err != nil || len(out) != 0 {
		t.Fatalf("a newer new file is fine: %v %v", err, out)
	}
	put("m/20260301000000_a.sql", file("9"))
	put("m/20260228000000_old.sql", file("4"))
	_ = os.Remove(filepath.Join(root, "db", "migrations", "m", "20260302000000_b.sql"))
	out, err := run(root, "main")
	if err != nil || rules(out) != "merged-file-edited,merged-file-removed,timestamp-order" {
		t.Fatalf("%v %v", err, out)
	}
	if _, err := run(root, "--output=x"); err == nil {
		t.Fatal("a base starting with - must be refused")
	}
	if _, err := run(root, "no-such-ref"); err == nil {
		t.Fatal("an unknown base must be a tool error, not a pass")
	}
}

func partTable(unique string) string {
	return "CREATE TABLE logs (id uuid, workspace_id uuid NOT NULL, kind text, created_at timestamptz, PRIMARY KEY (id, created_at), " + unique + ") PARTITION BY RANGE (created_at);\n" +
		"INSERT INTO partition_registry (partition_name) VALUES ('logs');\n" +
		"ALTER TABLE logs ENABLE ROW LEVEL SECURITY;\nALTER TABLE logs FORCE ROW LEVEL SECURITY;\n" +
		"CREATE POLICY p ON logs USING (workspace_id = nullif(current_setting('app.workspace_id', true), '')::uuid) WITH CHECK (workspace_id = nullif(current_setting('app.workspace_id', true), '')::uuid);"
}
