package main

import (
	"os"
	"path/filepath"
	"sort"
	"strings"
	"testing"
)

const eventsFile = "20260101000100_events_sync_audit.sql"

// platformTree copies the real modules.yaml and platform files into a temp root, applying edit to the U80 file.
func platformTree(t *testing.T, edit func(string) string) string {
	t.Helper()
	root, src := t.TempDir(), "../../../db/migrations"
	put := func(rel string, mod func(string) string) {
		b, err := os.ReadFile(filepath.Join(src, rel))
		if err != nil {
			t.Fatal(err)
		}
		dst := filepath.Join(root, "db", "migrations", rel)
		if err := os.MkdirAll(filepath.Dir(dst), 0o755); err != nil {
			t.Fatal(err)
		}
		if err := os.WriteFile(dst, []byte(mod(string(b))), 0o600); err != nil {
			t.Fatal(err)
		}
	}
	id := func(s string) string { return s }
	put("modules.yaml", id)
	put("platform/20260101000000_schema.sql", id)
	put("platform/"+eventsFile, edit)
	return root
}

func rulesOf(t *testing.T, root string) string {
	t.Helper()
	got, err := run(root, "")
	if err != nil {
		t.Fatal(err)
	}
	set := map[string]bool{}
	for _, f := range got {
		set[f.Rule] = true
	}
	var out []string
	for r := range set {
		out = append(out, r)
	}
	sort.Strings(out)
	return strings.Join(out, ",")
}

func TestEventsTablesFileIsClean(t *testing.T) {
	if got := rulesOf(t, platformTree(t, func(s string) string { return s })); got != "" {
		t.Fatalf("the real U80 migration has findings: %s", got)
	}
}

func TestEventsTablesNegativeCopies(t *testing.T) {
	cut := func(sub string) func(string) string {
		return func(s string) string {
			if !strings.Contains(s, sub) {
				t.Fatalf("fixture text %q not in the migration", sub)
			}
			return strings.Replace(s, sub, "", 1)
		}
	}
	cases := []struct {
		name string
		edit func(string) string
		want string
	}{
		{"FORCE removed from outbox", cut("ALTER TABLE outbox FORCE ROW LEVEL SECURITY;\n"), "tenant-force"},
		{"FORCE removed from audit_log", cut("ALTER TABLE audit_log FORCE ROW LEVEL SECURITY;\n"), "tenant-force"},
		{"FORCE removed from workspace_sync", cut("ALTER TABLE workspace_sync FORCE ROW LEVEL SECURITY;\n"), "tenant-force"},
		{"ENABLE removed from change_log", cut("ALTER TABLE change_log ENABLE ROW LEVEL SECURITY;\n"), "tenant-rls"},
		{"policy removed from consumer_inbox", func(s string) string {
			i := strings.Index(s, "CREATE POLICY ws_isolation ON consumer_inbox")
			return s[:i] + s[i+strings.Index(s[i:], "\n")+1:]
		}, "tenant-policy"},
		{"unique removed from audit_payloads", func(s string) string {
			i := strings.Index(s, "CREATE TABLE audit_payloads (")
			return s[:i] + strings.Replace(s[i:], "  UNIQUE (workspace_id, id, created_at)\n", "  CHECK (true)\n", 1)
		}, "tenant-unique"},
		{"pair unique with another third column on outbox", func(s string) string {
			return strings.Replace(s, "UNIQUE (workspace_id, id, created_at),\n  UNIQUE (workspace_id, idempotency_key", "UNIQUE (workspace_id, id, seq),\n  UNIQUE (workspace_id, idempotency_key", 1)
		}, "tenant-unique"},
	}
	for _, c := range cases {
		t.Run(c.name, func(t *testing.T) {
			if got := rulesOf(t, platformTree(t, c.edit)); got != c.want {
				t.Fatalf("rules %q, want %q", got, c.want)
			}
		})
	}
}
