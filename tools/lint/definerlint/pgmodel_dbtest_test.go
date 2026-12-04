//go:build dbtest

package main

import (
	"context"
	"crypto/rand"
	"encoding/hex"
	"os"
	"os/exec"
	"sort"
	"strings"
	"testing"
	"time"

	"github.com/jackc/pgx/v5"

	"github.com/manish96170/draqen-api/internal/platform/testkit/dockerargs"
)

const definersSQL = `SELECT p.oid::regprocedure::text || '|' || pg_get_userbyid(p.proowner) || '|' || has_function_privilege('public', p.oid, 'execute')::text || '|' ||
 coalesce((SELECT string_agg(pg_get_userbyid(a.grantee), ',' ORDER BY pg_get_userbyid(a.grantee)) FROM aclexplode(coalesce(p.proacl, acldefault('f', p.proowner))) a
  WHERE a.privilege_type = 'EXECUTE' AND a.grantee <> 0 AND a.grantee <> p.proowner), '')
FROM pg_proc p JOIN pg_namespace n ON n.oid = p.pronamespace
WHERE p.prosecdef AND n.nspname NOT IN ('pg_catalog', 'information_schema') AND n.nspname NOT LIKE 'pg\_%'`

// grantableSQL counts ACL entries with grant option on functions and relations of user schemas: the model records none.
const grantableSQL = `SELECT (SELECT count(*) FROM pg_proc p, aclexplode(p.proacl) a WHERE a.is_grantable AND p.pronamespace::regnamespace::text !~ '^(pg_|information_schema)')
 + (SELECT count(*) FROM pg_class c, aclexplode(c.relacl) a WHERE a.is_grantable AND c.relnamespace::regnamespace::text !~ '^(pg_|information_schema)')`

const partitionsSQL = `SELECT n.nspname || '.' || c.relname || '|' || (c.relrowsecurity AND c.relforcerowsecurity)::text || '|' || (SELECT count(*) FROM pg_policy WHERE polrelid = c.oid)::text
FROM pg_class c JOIN pg_namespace n ON n.oid = c.relnamespace
WHERE c.relispartition AND c.relkind IN ('r', 'p', 'f') AND n.nspname NOT IN ('pg_catalog', 'information_schema') AND n.nspname NOT LIKE 'pg\_%'`

// startPG runs a throwaway PostgreSQL in its own container (dq-u59-*, removed by name) and returns a superuser connection.
func startPG(t *testing.T) *pgx.Conn {
	t.Helper()
	if _, err := exec.LookPath("docker"); err != nil || exec.Command("docker", "info").Run() != nil {
		t.Skip("docker not available")
	}
	b := make([]byte, 6)
	_, _ = rand.Read(b)
	name, pw := "dq-u59-"+hex.EncodeToString(b), hex.EncodeToString(b)+"pw"
	if out, err := exec.Command("docker", dockerargs.PGRun(name, pw)...).CombinedOutput(); err != nil {
		t.Fatalf("cannot start the container: %s", out)
	}
	t.Cleanup(func() { _ = exec.Command("docker", "rm", "-fv", name).Run() })
	port, err := exec.Command("docker", "port", name, "5432/tcp").Output()
	if err != nil {
		t.Fatal(err)
	}
	var conn *pgx.Conn
	for end := time.Now().Add(60 * time.Second); time.Now().Before(end); time.Sleep(300 * time.Millisecond) {
		if conn, err = pgx.Connect(context.Background(), "postgres://postgres:"+pw+"@"+strings.TrimSpace(strings.Split(string(port), "\n")[0])+"/postgres?sslmode=disable"); err == nil {
			t.Cleanup(func() { _ = conn.Close(context.Background()) })
			return conn
		}
	}
	t.Fatal(err)
	return nil
}

// migrate applies the roles script and every Up statement of the tree as the privileged role; a statement PostgreSQL rejects fails the test.
func migrateAll(t *testing.T, conn *pgx.Conn) {
	t.Helper()
	roles, err := os.ReadFile(repoRoot + "/deploy/sql/draqen_roles.sql")
	if err != nil {
		t.Fatal(err)
	}
	files, err := load(repoRoot)
	if err != nil {
		t.Fatal(err)
	}
	sqls := []string{string(roles)}
	for _, f := range files {
		for _, st := range f.Stmts {
			sqls = append(sqls, st.Src)
		}
	}
	for i, q := range sqls {
		if _, err := conn.Exec(context.Background(), q, pgx.QueryExecModeSimpleProtocol); err != nil {
			t.Fatalf("statement %d: %v\n%s", i, err, quote(q))
		}
	}
}

// TestModelMatchesPostgres compares the lint's model with the catalogs of a really migrated database: the definer functions (signature,
// owner, PUBLIC execute, named grantees) and the partitions with their ENABLE and FORCE row level security. It is the backstop for whatever
// the text scanner cannot read, and it proves that every migration is valid SQL.
func TestModelMatchesPostgres(t *testing.T) {
	conn := startPG(t)
	migrateAll(t, conn)
	res, err := lint(repoRoot)
	if err != nil {
		t.Fatal(err)
	}
	var grantable int
	if err := conn.QueryRow(context.Background(), grantableSQL).Scan(&grantable); err != nil || grantable != 0 {
		t.Fatalf("ACL entries with grant option: %d (%v); the model does not record delegable grants", grantable, err)
	}
	for _, c := range []struct {
		what, sql string
		want      []string
	}{{"definer functions", definersSQL, res.Model.Definers}, {"partitions", partitionsSQL, res.Model.Partitions}} {
		rows, err := conn.Query(context.Background(), c.sql)
		if err != nil {
			t.Fatal(err)
		}
		var got []string
		for rows.Next() {
			var s string
			if err := rows.Scan(&s); err != nil {
				t.Fatal(err)
			}
			got = append(got, s)
		}
		rows.Close()
		sort.Strings(got)
		if strings.Join(got, "\n") != strings.Join(c.want, "\n") || len(got) == 0 {
			t.Errorf("%s differ\nlint:\n%s\npostgres:\n%s", c.what, strings.Join(c.want, "\n"), strings.Join(got, "\n"))
		}
	}
}
