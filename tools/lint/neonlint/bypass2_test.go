package main

import "testing"

func expect(t *testing.T, name string, files map[string]string, wantFinding bool) {
	t.Helper()
	got, err := fixture(t, files)
	if err != nil {
		t.Errorf("%s: error %v", name, err)
		return
	}
	if (len(got) > 0) != wantFinding {
		t.Errorf("%s: findings %q, want finding=%v", name, got, wantFinding)
	}
}

func TestSinkNonConstantSQLIsFlagged(t *testing.T) {
	w := "func w(d DB, q string) { d.Exec(q) }\n"
	for name, body := range map[string]string{
		"B01 join":          `func run(d DB) { d.Exec(strings.Join([]string{"SE", "T search_path = evil"}, "")) }`,
		"dynamic head":      `func run(d DB, n string) { d.Exec(n + " = 1") }`,
		"split verb":        `func run(d DB, n string) { d.Exec("SE" + n) }`,
		"dynamic SET":       `func run(d DB, n string) { d.Exec("SET " + n + " = 1") }`,
		"chain set_config":  `func run(d DB, n string) { d.Exec("SELECT set_config('a', 'b', " + n + ")") }`,
		"helper caller":     w + `func run(d DB) { w(d, strings.ToLower("A")) }`,
		"helper chain":      w + `func v(d DB, n string) { w(d, n) }` + "\n" + `func run(d DB) { v(d, strings.ToLower("A")) }`,
		"helper caller SET": w + `func run(d DB) { w(d, "SET search_path = x") }`,
		"interface":         `type X interface{ Exec(q string) }` + "\n" + `func w(x X, q string) { x.Exec(q) }` + "\n" + `func run(x X) { w(x, strings.ToLower("A")) }`,
		"var holding SET":   `func run(d DB) { q := "SET search_path = x"; d.Exec(q) }`,
	} {
		expect(t, name, goSrc(dbDecl+body), true)
	}
	for name, body := range map[string]string{
		"constant-headed chain": `func run(d DB, n string) { d.Exec("SELECT * FROM t WHERE id = " + n) }`,
		"helper constant":       w + `func run(d DB) { w(d, "SELECT 1") }`,
		"constant ident":        "const q = \"SELECT 1\"\nfunc run(d DB) { d.Exec(q) }",
		"single-assign var":     `func run(d DB) { q := "SELECT 1"; d.Exec(q) }`,
	} {
		expect(t, name, goSrc(dbDecl+body), false)
	}
}

func TestSessionStateBypasses(t *testing.T) {
	for name, q := range map[string]string{
		"B03 SET SCHEMA":       `SET SCHEMA 'other'`,
		"B03 quoted name":      `SET "search_path" TO other`,
		"B03 alter role":       `ALTER ROLE r SET search_path = evil`,
		"B03 alter database":   `ALTER DATABASE d SET search_path = evil`,
		"B03 alter role in db": `ALTER ROLE r IN DATABASE d RESET ALL`,
		"B03 set_config var":   `SELECT set_config('search_path', 'x', $1)`,
		"B03 set_config 2 arg": `SELECT set_config('search_path', 'x')`,
		"B03 SET SESSION":      `SET SESSION search_path = x`,
		"B03 dotted guc":       `SET app.x TO 1`,
		"M01 dashes in string": `SELECT '--'; SET search_path = evil`,
		"M01 block in string":  `SELECT '/*'; SET search_path = evil; SELECT '*/'`,
		"M01 nested comment":   `/* a /* b */ SET search_path = x */ SET search_path = evil`,
		"M01 dollar body":      `DO $$ BEGIN SET search_path = evil; END $$`,
		"M01 E string":         `SELECT E'\\'; SET search_path = evil`,
		"M03 reset":            `RESET ALL`,
		"M03 temp table":       `CREATE TEMP TABLE x (i int)`,
		"M03 temp preserve":    `CREATE TEMPORARY TABLE x (i int) ON COMMIT PRESERVE ROWS`,
		"M03 with hold":        `DECLARE c CURSOR WITH HOLD FOR SELECT 1`,
		"M03 notify":           `NOTIFY c`,
		"M03 load":             `LOAD 'x'`,
		"unterminated string":  `SELECT 'abc`,
	} {
		expect(t, name, goSrc(viaExec("`"+q+"`")), true)
		expect(t, name+" in sqlc file", map[string]string{"db/queries/issues/q.sql": q + ";"}, true)
	}
}

func TestTransactionLocalFormsAllowed(t *testing.T) {
	for name, q := range map[string]string{
		"set local":       `SET LOCAL search_path = x`,
		"set tx":          `SET TRANSACTION READ ONLY`,
		"constraints":     `SET CONSTRAINTS ALL DEFERRED`,
		"set_config true": `SELECT set_config('app.x', $1, true)`,
		"set_config 't'":  `SELECT set_config('app.x', $1, 't')`,
		"temp drop":       `CREATE TEMP TABLE x (i int) ON COMMIT DROP`,
		"comment mention": "SELECT 1 -- SET search_path = x\n",
		"string mention":  `SELECT 'SET search_path = x; LISTEN c'`,
		"quoted col":      `SELECT "set", "listen" FROM t`,
	} {
		expect(t, name, goSrc(viaExec("`"+q+"`")), false)
		expect(t, name+" in sqlc file", map[string]string{"db/queries/issues/q.sql": q + ";"}, false)
	}
}

func TestProseIsNotSQL(t *testing.T) {
	expect(t, "M04 prose", goSrc(`var message = "listen carefully"`), false)
	expect(t, "M04 prose reset", goSrc(`var message = "reset your password"`), false)
	expect(t, "M04 reaching a sink", goSrc(viaExec(`"listen carefully"`)), true)
}

func TestSqlcQueryTree(t *testing.T) {
	expect(t, "B02", map[string]string{"db/queries/issues/query.sql": "-- name: X :exec\nSET search_path = foreign_schema;"}, true)
	expect(t, "B02 nested dir", map[string]string{"db/queries/a/b/q.sql": "LISTEN c;"}, true)
	expect(t, "B02 advisory", map[string]string{"db/queries/a/q.sql": "SELECT pg_advisory_lock(1);"}, true)
	expect(t, "B02 unclassified", map[string]string{"db/queries/a/q.txt": "SET x = 1"}, true)
	expect(t, "gitkeep", map[string]string{"db/queries/a/.gitkeep": ""}, false)
	expect(t, "clean query", map[string]string{"db/queries/a/q.sql": "-- name: Get :one\nSELECT * FROM t WHERE id = $1;"}, false)
}

func TestMigrationQuotedAndDollar(t *testing.T) {
	for name, sql := range map[string]string{
		"M02 quoted schema":  `SELECT "neon".project_id();`,
		"M02 mixed case":     `SELECT "Neon".f(), NEON.g();`,
		"M02 quoted ext":     `CREATE EXTENSION IF NOT EXISTS "neon";`,
		"M02 in dollar body": `DO $$ BEGIN PERFORM neon.f(); END $$;`,
		"M02 unterminated":   `SELECT 'x`,
	} {
		expect(t, name, map[string]string{"db/migrations/core/0001.sql": sql}, true)
	}
	expect(t, "neon in a string", map[string]string{"db/migrations/core/0001.sql": `COMMENT ON TABLE t IS 'neon.x and neon_y';`}, false)
}

func TestVacuousScanFailsClosed(t *testing.T) {
	dir := t.TempDir()
	if _, err := check(dir, true); err == nil {
		t.Fatalf("empty root must be an error in strict mode, got %v", err)
	}
	if _, err := fixture(t, map[string]string{"internal/a/a.go": "package a\n"}); err != nil {
		t.Fatal(err)
	}
}
