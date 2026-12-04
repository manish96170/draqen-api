package testkit

import (
	"context"
	"sort"
	"strings"
	"testing"

	"github.com/jackc/pgx/v5"
)

const appPrivsSQL = `SELECT c.relname || '.' || coalesce(a.attname, '') || ':' || p
 FROM pg_class c JOIN pg_attribute a ON a.attrelid = c.oid AND a.attnum > 0 AND NOT a.attisdropped, unnest(ARRAY['SELECT', 'INSERT', 'UPDATE']) p
 WHERE c.relkind IN ('r', 'p') AND c.relnamespace IN ('public'::regnamespace, 'platform'::regnamespace) AND has_column_privilege('draqen_app', c.oid, a.attnum, p)
 UNION ALL SELECT c.relname || '.:DELETE' FROM pg_class c WHERE c.relkind IN ('r', 'p') AND c.relnamespace IN ('public'::regnamespace, 'platform'::regnamespace)
   AND has_table_privilege('draqen_app', c.oid, 'DELETE')`

func appPrivs(t *testing.T, cn *pgx.Conn) map[string]bool {
	t.Helper()
	rows, err := cn.Query(context.Background(), appPrivsSQL)
	if err != nil {
		t.Fatal(err)
	}
	defer rows.Close()
	m := map[string]bool{}
	for rows.Next() {
		var s string
		if err := rows.Scan(&s); err != nil {
			t.Fatal(err)
		}
		m[s] = true
	}
	return m
}

// Conformance: the testkit matrix (template_grants.sql with its fixture-only filter removed, applied after a REVOKE of every table right of
// draqen_app) gives draqen_app nothing the real migration does not give it, and the fixture-only script does not change a migrated table.
func TestTestkitGrantsAreASubsetOfTheMigration(t *testing.T) {
	d := NewDB(t)
	ctx := context.Background()
	cn, err := pgx.Connect(ctx, d.c.migrateDSN(d.Name))
	if err != nil {
		t.Fatal(err)
	}
	defer func() { _ = cn.Close(ctx) }()
	real := appPrivs(t, cn)
	if len(real) < 100 {
		t.Fatalf("only %d privileges seen on the migrated schema", len(real))
	}
	if _, err := cn.Exec(ctx, templateGrantsSQL, pgx.QueryExecModeSimpleProtocol); err != nil {
		t.Fatal(err)
	}
	if after := appPrivs(t, cn); len(after) != len(real) {
		t.Fatalf("the fixture-only grants changed a migrated table (%d -> %d privileges)", len(real), len(after))
	}
	if !strings.Contains(templateGrantsSQL, "/*fixture-only*/ AND c.relacl IS NULL") {
		t.Fatal("the fixture-only marker is gone from template_grants.sql")
	}
	full := strings.Replace(templateGrantsSQL, "/*fixture-only*/ AND c.relacl IS NULL", "", 1)
	if _, err := cn.Exec(ctx, full, pgx.QueryExecModeSimpleProtocol); err != nil {
		t.Fatal(err)
	}
	tk := appPrivs(t, cn)
	var extra []string
	for p := range tk {
		if !real[p] {
			extra = append(extra, p)
		}
	}
	sort.Strings(extra)
	if len(extra) > 0 {
		t.Fatalf("the testkit gives draqen_app %d privileges the migration does not: %v", len(extra), extra[:min(len(extra), 10)])
	}
	if len(tk) == 0 || len(tk) > len(real) {
		t.Fatalf("testkit matrix empty or larger than the migration: %d vs %d", len(tk), len(real))
	}
	t.Logf("migration: %d privileges for draqen_app; testkit matrix: %d, all contained", len(real), len(tk))
}
