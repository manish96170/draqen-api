//go:build dbtest

package roles

import (
	"context"
	"io/fs"
	"os"
	"path/filepath"
	"strings"
	"testing"

	"github.com/manish96170/draqen-api/internal/platform/events"
)

// partitionDiffs lists every partition (any depth) whose table or column privileges differ from its parent for a runtime role, the definer or the
// migration role. A partition created after bootstrap (the U67 job) carries no ACL, so it shows up here until it is granted like its parent.
func partitionDiffs(t testing.TB, e *env) []string {
	t.Helper()
	return column(t, e, `SELECT r.rolname || ': ' || c.relname || ' differs from ' || p.relname || ' on ' || d.what
	  FROM pg_inherits i JOIN pg_class p ON p.oid = i.inhparent JOIN pg_class c ON c.oid = i.inhrelid
	  JOIN pg_roles r ON r.rolname IN ('draqen_app', 'draqen_worker', 'draqen_system', 'draqen_authn', 'draqen_public', 'draqen_reporting', 'draqen_definer', 'draqen_migrate')
	  CROSS JOIN LATERAL (
	    SELECT a.attname || ':' || priv AS what FROM pg_attribute a, unnest(ARRAY['SELECT', 'INSERT', 'UPDATE']) priv
	      WHERE a.attrelid = p.oid AND a.attnum > 0 AND NOT a.attisdropped
	        AND has_column_privilege(r.oid, p.oid, a.attname, priv) IS DISTINCT FROM has_column_privilege(r.oid, c.oid, a.attname, priv)
	    UNION ALL SELECT 'DELETE' WHERE has_table_privilege(r.oid, p.oid, 'DELETE') <> has_table_privilege(r.oid, c.oid, 'DELETE')) d`)
}

// F3 (b): the gap is visible. A new partition without the parent's grants fails this check; granting it like the parent clears it.
func TestNewPartitionWithoutGrantsIsListed(t *testing.T) {
	e := setup(t)
	if d := partitionDiffs(t, e); len(d) > 0 {
		t.Fatalf("partitions differ from their parent: %v", d)
	}
	su := e.conn(t, "postgres", "draqen")
	for _, q := range []string{
		`CREATE TABLE outbox_2027_03_01 PARTITION OF outbox FOR VALUES FROM ('2027-03-01 00:00:00+00') TO ('2027-03-02 00:00:00+00')`,
		`CREATE TABLE consumer_inbox_2027_03_01 PARTITION OF consumer_inbox FOR VALUES FROM ('2027-03-01 00:00:00+00') TO ('2027-03-02 00:00:00+00')`} {
		if _, err := su.Exec(context.Background(), q); err != nil {
			t.Fatal(err)
		}
	}
	d := strings.Join(partitionDiffs(t, e), "\n")
	for _, want := range []string{"draqen_system: outbox_2027_03_01 differs from outbox", "draqen_definer: outbox_2027_03_01 differs from outbox", "draqen_system: consumer_inbox_2027_03_01 differs from consumer_inbox",
		"draqen_definer: consumer_inbox_2027_03_01 differs from consumer_inbox", "draqen_app: outbox_2027_03_01 differs from outbox"} {
		if !strings.Contains(d, want) {
			t.Errorf("not listed: %q in\n%s", want, d)
		}
	}
}

// copyWithout copies the migration tree except files whose name starts with prefix.
func copyWithout(t *testing.T, prefixes ...string) fs.FS {
	t.Helper()
	dst := t.TempDir()
	src := filepath.Join(root, "db", "migrations")
	err := filepath.WalkDir(src, func(p string, d fs.DirEntry, err error) error {
		rel, _ := filepath.Rel(src, p)
		if err != nil || rel == "." {
			return err
		}
		if d.IsDir() {
			return os.MkdirAll(filepath.Join(dst, rel), 0o755)
		}
		for _, prefix := range prefixes {
			if strings.HasPrefix(d.Name(), prefix) {
				return nil
			}
		}
		b, err := os.ReadFile(p)
		if err != nil {
			return err
		}
		return os.WriteFile(filepath.Join(dst, rel), b, 0o644)
	})
	if err != nil {
		t.Fatal(err)
	}
	return os.DirFS(dst)
}

// F3 (a): migration 520 names the bootstrap partitions, as migration 500 does (migrationlint refuses DO blocks and bulk grants). On a database whose
// retention job already dropped one of them it fails closed, nothing half applied; recreating the empty partition lets it pass. This is a documented
// operating rule (ROLES-GRANTS.md): apply 520 before the bootstrap partitions expire, or recreate the dropped partitions first.
func TestMigration520FailsClosedWhenABootstrapPartitionWasDropped(t *testing.T) {
	e := setupFS(t, copyWithout(t, "20260101000520_", "20260101000650_")) // 650 redefines the function 520 creates
	ctx := context.Background()
	su := e.conn(t, "postgres", "draqen")
	if _, err := su.Exec(ctx, `DROP TABLE outbox_2026_11_22`); err != nil {
		t.Fatal(err)
	}
	e.mig = nil
	e.expectMigrationFailure(t, "42P01")
	var n int
	if err := su.QueryRow(ctx, `SELECT count(*) FROM pg_proc WHERE proname = 'read_outbox_envelope'`).Scan(&n); err != nil || n != 0 {
		t.Fatalf("a failed 520 left %d functions behind: %v", n, err)
	}
	if _, err := e.conn(t, "draqen_migrate", "draqen").Exec(ctx, `CREATE TABLE outbox_2026_11_22 PARTITION OF outbox FOR VALUES FROM ('2026-11-22 00:00:00+00') TO ('2026-11-23 00:00:00+00')`); err != nil {
		t.Fatal(err)
	}
	if _, err := e.conn(t, "draqen_migrate", "draqen").Exec(ctx, `GRANT INSERT ON outbox_2026_11_22 TO draqen_app; GRANT SELECT (id, created_at, workspace_id, sync_id, seq, type, ordering_key, topics, relayed_at, attempts, next_attempt_at),
	  UPDATE (relayed_at, attempts, next_attempt_at), INSERT (id, created_at, workspace_id, sync_id, seq, type, entity_type, entity_id, ordering_key, topics, envelope, idempotency_key) ON outbox_2026_11_22 TO draqen_system;
	  GRANT SELECT (id, created_at, workspace_id, envelope) ON outbox_2026_11_22 TO draqen_definer;
	  GRANT INSERT (id, created_at, workspace_id, sync_id, seq, type, entity_type, entity_id, ordering_key, topics, envelope, idempotency_key) ON outbox_2026_11_22 TO draqen_definer`); err != nil {
		t.Fatal(err)
	}
	if got := e.migrateUp(t); got == 0 {
		t.Fatal("520 did not apply after the partition was recreated")
	}
	// R2-3: a child recreated with the grants but WITHOUT ENABLE and FORCE ROW LEVEL SECURITY exposes its rows directly: the role contract and a direct access see it
	if _, err := su.Exec(ctx, `INSERT INTO outbox_2026_11_22 (id, created_at, workspace_id, seq, type, entity_type, entity_id, ordering_key, topics, envelope, idempotency_key)
	  VALUES (gen_random_uuid(), '2026-11-22 10:00+00', $1, 0, 'x', 'x', gen_random_uuid(), 'k', '{}', '{}', 'k')`, wsA); err != nil {
		t.Fatal(err)
	}
	sys := e.conn(t, "draqen_system", "draqen")
	direct := func() int {
		var n int
		if err := sys.QueryRow(ctx, `SELECT count(*) FROM outbox_2026_11_22`).Scan(&n); err != nil {
			t.Fatal(err)
		}
		return n
	}
	if err := events.CheckRoleContract(ctx, sys); err == nil || !strings.Contains(err.Error(), "a partition of outbox lacks FORCE") {
		t.Fatalf("the contract accepted a child without row level security: %v", err)
	}
	if direct() != 1 {
		t.Fatal("the recreated child without RLS does not expose its row: the check proves nothing")
	}
	if _, err := e.conn(t, "draqen_migrate", "draqen").Exec(ctx, `ALTER TABLE outbox_2026_11_22 ENABLE ROW LEVEL SECURITY; ALTER TABLE outbox_2026_11_22 FORCE ROW LEVEL SECURITY`); err != nil {
		t.Fatal(err)
	}
	if err := events.CheckRoleContract(ctx, sys); err != nil {
		t.Fatalf("a child with ENABLE, FORCE and no policy must pass the contract: %v", err)
	}
	if direct() != 0 {
		t.Fatal("a child with FORCE RLS and no policy must reach no row directly")
	}
	if d := partitionDiffs(t, e); len(d) > 0 {
		t.Fatalf("grant parity: %v", d)
	}
}
