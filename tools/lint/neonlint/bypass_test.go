package main

import (
	"os"
	"path/filepath"
	"strings"
	"testing"
)

func fixture(t *testing.T, files map[string]string) ([]string, error) {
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
	out, err := check(root, false)
	var s []string
	for _, f := range out {
		s = append(s, f.String())
	}
	return s, err
}

const gf = "internal/billing/store.go"

func goSrc(body string) map[string]string {
	return map[string]string{gf: "package billing\n" + body,
		"internal/platform/db/db.go": "package db\ntype DB struct{}\nfunc (DB) Exec(q string, a ...any) {}\n"}
}

// dbDecl brings in the platform db package (a sink by package identity) as DB.
const dbDecl = "import db \"github.com/manish96170/draqen-api/internal/platform/db\"\ntype DB = db.DB\n"

func viaExec(q string) string { return dbDecl + "func run(d DB) { d.Exec(" + q + ") }\n" }

func TestRequestPathForms(t *testing.T) {
	bad := map[string]string{
		"plain SET":          `var q = "SET search_path = x"`,
		"lower case set":     `var q = "set statement_timeout to 5"`,
		"SET SESSION":        `var q = "SET SESSION AUTHORIZATION foo"`,
		"SET ROLE":           `var q = "SET ROLE draqen_app"`,
		"raw string":         "var q = `\n  SET\n  work_mem = '1MB'`",
		"concatenated":       `var q = "SE" + "T search_path = x"`,
		"const ident":        "const head = \"SET \"\nvar q = head + \"x = 1\"",
		"const concat ident": dbDecl + "const a = \"LIS\"\nconst b = a + \"TEN ch\"\nfunc run(d DB) { d.Exec(b) }",
		"run time head":      dbDecl + `func f(d DB, n string) { d.Exec("SET " + n + " = 1") }`,
		"after comment":      "var q = \"-- x\\nSET a = 1\"",
		"second statement":   `var q = "SELECT 1; SET a = 1"`,
		"listen":             viaExec(`"LISTEN events"`),
		"unlisten":           viaExec(`"UNLISTEN *"`),
		"advisory":           `var q = "SELECT pg_advisory_lock(1)"`,
		"try advisory":       `var q = "SELECT pg_try_advisory_lock_shared(1)"`,
		"advisory unlock":    `var q = "SELECT pg_advisory_unlock_all()"`,
		"prepare":            viaExec(`"PREPARE s AS SELECT 1"`),
		"deallocate":         viaExec(`"DEALLOCATE ALL"`),
		"discard":            viaExec(`"DISCARD ALL"`),
		"set_config false":   `var q = "SELECT set_config('app.x', $1, false)"`,
		"set_config 'f'":     `var q = "SELECT set_config('app.x', $1, 'f')"`,
		"in a func literal":  dbDecl + `var f = func(d DB) { d.Exec("LISTEN c") }`,
		"in a goroutine":     dbDecl + `func g(d DB) { go func() { d.Exec("LISTEN c") }() }`,
	}
	for name, body := range bad {
		got, err := fixture(t, goSrc(body))
		if err != nil || len(got) == 0 {
			t.Errorf("%s: not flagged (err %v): %q", name, err, got)
		}
	}
}

func TestRequestPathAllowed(t *testing.T) {
	ok := map[string]string{
		"set local":        `var q = "SET LOCAL statement_timeout = 5"`,
		"set transaction":  `var q = "SET TRANSACTION ISOLATION LEVEL SERIALIZABLE"`,
		"xact advisory":    `var q = "SELECT pg_advisory_xact_lock($1)"`,
		"try xact":         `var q = "SELECT pg_try_advisory_xact_lock($1)"`,
		"set_config true":  `var q = "SELECT set_config('app.x', $1, true)"`,
		"prose":            `var q = "replaces the fields; set one or the other"`,
		"comment mention":  "// SET a = 1 and LISTEN c\nvar q = 1",
		"identifier unset": `var q = "SELECT offset_set FROM t"`,
	}
	for name, body := range ok {
		if got, err := fixture(t, goSrc(body)); err != nil || len(got) != 0 {
			t.Errorf("%s: false positive (err %v): %q", name, err, got)
		}
	}
}

func TestOutOfScope(t *testing.T) {
	for _, rel := range []string{"internal/platform/migrate/x.go", "internal/platform/testkit/x.go", "cmd/dq/x.go", "internal/platform/partitions/create.go", "internal/platform/partitions/lock.go", "internal/platform/partitions/grants.go", "internal/billing/x_test.go", "pkg/x.go"} {
		if got, _ := fixture(t, map[string]string{rel: "package x\nvar q = \"LISTEN c\"\n"}); len(got) != 0 {
			t.Errorf("%s flagged: %q", rel, got)
		}
	}
}

func TestPartitionsGateStaysInScope(t *testing.T) {
	if !inScope("internal/platform/partitions/gate.go") || inScope("internal/platform/partitions/create.go") {
		t.Error("only create.go, lock.go and grants.go of the partition job are out of scope")
	}
}

// The pgx package is stood in by a stub module whose path has the pgx prefix: type-checking the real pgx dependency tree from source
// cost ~90 s per fixture (go/build runs `go list` per import). The real tree run of neonlint covers the real pgx.
const stubMod = "module github.com/jackc/pgx/v5\n"

func TestPgxObjects(t *testing.T) {
	stub := "package stub\ntype Conn struct{}\nfunc (*Conn) Prepare(a, b string) {}\nfunc (*Conn) Close() {}\n"
	src := "package billing\nimport p \"github.com/jackc/pgx/v5/internal/stub\"\nfunc f(c *p.Conn) { c.Prepare(\"a\", \"b\") }\n"
	got, err := fixture(t, map[string]string{"go.mod": stubMod, "internal/stub/s.go": stub, gf: src})
	if err != nil || len(got) != 1 || !strings.Contains(got[0], "Prepare") {
		t.Fatalf("aliased pgx Prepare not flagged: %q %v", got, err)
	}
	other := "package billing\ntype T struct{}\nfunc (T) Prepare() {}\nfunc f(t T) { t.Prepare() }\n"
	if got, _ := fixture(t, map[string]string{gf: other}); len(got) != 0 {
		t.Fatalf("same-named method of another type flagged: %q", got)
	}
}

func TestMigrations(t *testing.T) {
	mig := func(sql string) map[string]string { return map[string]string{"db/migrations/core/0001_x.sql": sql} }
	for name, sql := range map[string]string{
		"extension":  "CREATE EXTENSION IF NOT EXISTS neon;",
		"quoted":     `CREATE EXTENSION "neon";`,
		"schema":     "SELECT neon.project_id();",
		"role":       "GRANT x TO neon_superuser;",
		"jwt":        "CREATE EXTENSION pg_session_jwt;",
		"after text": "-- ok\nSELECT 1;\nGRANT neon_auth TO a;",
	} {
		if got, err := fixture(t, mig(sql)); err != nil || len(got) != 1 {
			t.Errorf("%s: want 1 finding, got %q (%v)", name, got, err)
		}
	}
	if got, _ := fixture(t, mig("-- neon_superuser is not used here\n/* neon. */ CREATE TABLE neon_free (a int);")); len(got) != 1 {
		t.Errorf("comment masked, table identifier neon_free should still be flagged once: %q", got)
	}
	if got, _ := fixture(t, mig("-- neon only in a comment\nCREATE TABLE t (a int);")); len(got) != 0 {
		t.Errorf("comment flagged: %q", got)
	}
}

func TestMigrationLineNumber(t *testing.T) {
	got, _ := fixture(t, map[string]string{"db/migrations/core/0001_x.sql": "SELECT 1;\n\nCREATE EXTENSION neon;\n"})
	if len(got) != 1 || !strings.Contains(got[0], "0001_x.sql:3:") {
		t.Fatalf("line number wrong: %q", got)
	}
}

func TestMalformedInputFailsClosed(t *testing.T) {
	if _, err := fixture(t, map[string]string{gf: "package billing\nfunc ("}); err == nil {
		t.Fatal("unparseable Go file must be an error, not a pass")
	}
}
