package runtimeschema

import (
	"os"
	"os/exec"
	"path/filepath"
	"strings"
	"testing"
	"time"

	"github.com/manish96170/draqen-api/internal/platform/migrate"
)

const runtimeFile = "20260101000300_platform_runtime.sql"
const runtimeVersion = 20260101000300

var instanceTables = []string{"job_kinds", "plans", "feature_registry", "plan_entitlements", "instance_config"}
var tenantTables = []string{"jobs", "daily_job_runs", "idempotency_keys", "workspace_plans", "workspace_entitlement_overrides",
	"usage_counters", "rate_limit_buckets", "rate_limit_overrides", "api_usage_hourly", "feature_flags"}

func TestFileLoadsExpandOnlyAndCreatesEveryTable(t *testing.T) {
	_, files, err := migrate.Load(os.DirFS("../../../db/migrations"))
	if err != nil {
		t.Fatal(err)
	}
	var got *migrate.File
	prev := int64(0)
	for i := range files {
		if files[i].Module != "platform" {
			continue
		}
		if files[i].Version <= prev {
			t.Fatalf("platform files out of order at %s", files[i].Name)
		}
		prev = files[i].Version
		if files[i].Version == runtimeVersion {
			got = &files[i]
		}
	}
	if got == nil || got.Phase != migrate.Expand || got.NoTx || len(got.Down) != 0 {
		t.Fatalf("runtime file missing, not expand, notx or with a Down section: %+v", got)
	}
	up := strings.ToLower(strings.Join(got.Up, "\n"))
	for _, tb := range append(append([]string{}, instanceTables...), tenantTables...) {
		if !strings.Contains(up, "create table "+tb+" (") {
			t.Errorf("migration does not create %s", tb)
		}
	}
	for _, bad := range []string{"drop ", "partition_registry", "grant ", "create role"} {
		if strings.Contains(up, bad) {
			t.Errorf("migration contains %q (partition_registry belongs to U80, grants to the roles migration)", bad)
		}
	}
}

// lintTree copies modules.yaml and every platform file into a temp root, applying edit to the runtime file.
func lintTree(t *testing.T, edit func(string) string) string {
	t.Helper()
	src, root := "../../../db/migrations", t.TempDir()
	dst := filepath.Join(root, "db", "migrations")
	ents, err := os.ReadDir(filepath.Join(src, "platform"))
	if err != nil {
		t.Fatal(err)
	}
	copyFile := func(rel string, mod func(string) string) {
		b, err := os.ReadFile(filepath.Join(src, rel))
		if err != nil {
			t.Fatal(err)
		}
		if err := os.MkdirAll(filepath.Dir(filepath.Join(dst, rel)), 0o755); err != nil {
			t.Fatal(err)
		}
		if err := os.WriteFile(filepath.Join(dst, rel), []byte(mod(string(b))), 0o600); err != nil {
			t.Fatal(err)
		}
	}
	copyFile("modules.yaml", func(s string) string { return s })
	for _, e := range ents {
		mod := func(s string) string { return s }
		if e.Name() == runtimeFile {
			mod = edit
		}
		copyFile("platform/"+e.Name(), mod)
	}
	return root
}

func lint(t *testing.T, root string) (string, error) {
	t.Helper()
	tool, err := filepath.Abs("../../../tools/lint/migrationlint")
	if err != nil {
		t.Fatal(err)
	}
	cmd := exec.Command("go", "run", tool, "-root", root)
	cmd.WaitDelay = 5 * time.Second
	out, err := cmd.CombinedOutput()
	return string(out), err
}

func TestMigrationlintCleanAndNegativeCopies(t *testing.T) {
	if out, err := lint(t, lintTree(t, func(s string) string { return s })); err != nil {
		t.Fatalf("the real file has findings: %v\n%s", err, out)
	}
	cases := []struct{ name, cut, rule string }{
		{"FORCE removed from jobs", "ALTER TABLE jobs FORCE ROW LEVEL SECURITY;\n", "tenant-force"},
		{"FORCE removed from rate_limit_buckets", "ALTER TABLE rate_limit_buckets FORCE ROW LEVEL SECURITY;\n", "tenant-force"},
		{"ENABLE removed from usage_counters", "ALTER TABLE usage_counters ENABLE ROW LEVEL SECURITY;\n", "tenant-rls"},
		{"unique removed from api_usage_hourly", "  PRIMARY KEY (workspace_id, hour, credential_kind, credential_id, endpoint),\n  UNIQUE (workspace_id, id)\n", "tenant-unique"},
	}
	for _, c := range cases {
		t.Run(c.name, func(t *testing.T) {
			edit := func(s string) string {
				if !strings.Contains(s, c.cut) {
					t.Fatalf("fixture text %q not in the migration", c.cut)
				}
				repl := ""
				if c.rule == "tenant-unique" {
					repl = "  PRIMARY KEY (workspace_id, hour, credential_kind, credential_id, endpoint)\n"
				}
				return strings.Replace(s, c.cut, repl, 1)
			}
			out, err := lint(t, lintTree(t, edit))
			if err == nil || !strings.Contains(out, c.rule) {
				t.Fatalf("want a %s finding, got err=%v out=%s", c.rule, err, out)
			}
		})
	}
}
