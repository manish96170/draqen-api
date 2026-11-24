package main

import "testing"

func TestRound2DynamicSuffixAndAliases(t *testing.T) {
	for name, body := range map[string]string{
		"R2-B01 dynamic suffix":   `func run(d DB, x string) { d.Exec("SELECT 1; " + x) }`,
		"R2-B01 dynamic mid":      `func run(d DB, x string) { d.Exec("SELECT " + x + " FROM t") }`,
		"R2-B01 method value":     `func run(d DB, x string) { e := d.Exec; e(x) }`,
		"R2-B01 method value arg": `func use(f func(string, ...any)) {}` + "\n" + `func run(d DB) { use(d.Exec) }`,
		"R2-B01 field":            `type S struct{ name string }` + "\n" + `func run(d DB, s S) { d.Exec("CREATE TEMP TABLE " + s.name + " (a int) ON COMMIT DROP") }`,
	} {
		expect(t, name, goSrc(dbDecl+body), true)
	}
	for name, body := range map[string]string{
		"integer":   `func run(d DB, n int) { d.Exec("SELECT * FROM t LIMIT " + strconv.Itoa(n)) }`,
		"sanitized": `func run(d DB, n string) { d.Exec("SELECT * FROM " + pgx.Identifier{n}.Sanitize()) }`,
	} {
		src := "import (\"strconv\"\npgx \"github.com/jackc/pgx/v5/internal/stub\"\ndb \"github.com/jackc/pgx/v5/internal/platform/db\")\ntype DB = db.DB\nvar _ = strconv.Itoa\nvar _ = pgx.Identifier{}\n" + body
		files := goSrc(src)
		files["go.mod"] = stubMod
		files["internal/stub/s.go"] = "package stub\ntype Identifier []string\nfunc (Identifier) Sanitize() string { return \"\" }\n"
		files["internal/platform/db/db.go"] = "package db\ntype DB struct{}\nfunc (DB) Exec(q string, a ...any) {}\n"
		expect(t, name, files, false)
	}
}

func TestRound2LoggerIsNotSQL(t *testing.T) {
	expect(t, "logger Exec", goSrc("type L struct{}\nfunc (L) Exec(s string) {}\nfunc run(l L) { l.Exec(\"listen carefully\") }"), false)
	expect(t, "string value", goSrc(`var message = "reset your password"`), false)
}

func TestRound2QuotedBuiltins(t *testing.T) {
	for name, q := range map[string]string{
		"quoted advisory":   `SELECT pg_catalog."pg_advisory_lock"(1)`,
		"quoted set_config": `SELECT pg_catalog."set_config"('search_path','x',false)`,
		"bare quoted":       `SELECT "pg_try_advisory_lock"(1)`,
		"quoted unlock":     `SELECT "pg_advisory_unlock_all"()`,
	} {
		expect(t, name, goSrc(viaExec("`"+q+"`")), true)
		expect(t, name+" sqlc", map[string]string{"db/queries/a/q.sql": q + ";"}, true)
	}
	for _, q := range []string{`SELECT pg_catalog."pg_advisory_xact_lock"(1)`, `SELECT pg_catalog."set_config"('app.x','y',true)`} {
		expect(t, q, map[string]string{"db/queries/a/q.sql": q + ";"}, false)
	}
}

func TestRound2PlpgsqlExecute(t *testing.T) {
	for name, q := range map[string]string{
		"literal SET":    `DO $$ BEGIN EXECUTE 'SET search_path = evil'; END $$`,
		"literal in if":  `DO $$ BEGIN IF true THEN EXECUTE 'LISTEN c'; END IF; END $$`,
		"dollar literal": `DO $$ BEGIN EXECUTE $q$SET search_path = evil$q$; END $$`,
		"format":         `DO $$ BEGIN EXECUTE format('SET search_path = %I', 'x'); END $$`,
		"concatenated":   `DO $$ BEGIN EXECUTE 'SET ' || 'search_path = x'; END $$`,
		"function body":  `CREATE FUNCTION f() RETURNS void LANGUAGE plpgsql AS $$ BEGIN EXECUTE 'RESET ALL'; END $$`,
		"nested literal": `DO $$ BEGIN EXECUTE 'DO $x$ BEGIN SET search_path = e; END $x$'; END $$`,
		"set in body":    `DO $$ BEGIN SET search_path = evil; END $$`,
	} {
		expect(t, name, goSrc(viaExec("`"+q+"`")), true)
		expect(t, name+" sqlc", map[string]string{"db/queries/a/q.sql": q + ";"}, true)
	}
	expect(t, "safe literal", map[string]string{"db/queries/a/q.sql": `DO $$ BEGIN EXECUTE 'SELECT 1'; END $$;`}, false)
	for name, sql := range map[string]string{
		"literal neon": `DO $$ BEGIN EXECUTE 'SELECT neon.project_id()'; END $$;`,
		"format":       `DO $$ BEGIN EXECUTE format('CREATE EXTENSION %I', 'neon'); END $$;`,
	} {
		expect(t, "migration "+name, map[string]string{"db/migrations/core/1.sql": sql}, true)
	}
	expect(t, "migration plain DO", map[string]string{"db/migrations/core/1.sql": `DO $$ BEGIN PERFORM 1; END $$;`}, false)
}

func TestRound2MalformedAndData(t *testing.T) {
	for name, q := range map[string]string{
		"from where": `SELECT FROM WHERE`, "dangling": `SELECT a FROM t WHERE`, "unbalanced": `SELECT (a FROM t`,
		"unknown head": `FROBNICATE the thing`, "where group": `SELECT a FROM t WHERE GROUP BY a`,
	} {
		expect(t, name, goSrc(viaExec("`"+q+"`")), true)
		expect(t, name+" sqlc", map[string]string{"db/queries/a/q.sql": q + ";"}, true)
		expect(t, name+" migration", map[string]string{"db/migrations/core/1.sql": q + ";"}, true)
	}
	for _, q := range []string{`SELECT extract(year FROM now())`, `SELECT substring(a FROM 1) FROM t WHERE a IS DISTINCT FROM b`,
		`WITH x AS (SELECT 1) SELECT * FROM x ORDER BY 1 LIMIT 1`, `DELETE FROM t WHERE id = $1`, `SELECT $$SET search_path = x$$`, `SELECT $$listen carefully$$`} {
		expect(t, q, map[string]string{"db/queries/a/q.sql": q + ";"}, false)
		expect(t, q+" migration", map[string]string{"db/migrations/core/1.sql": q + ";"}, false)
	}
}
