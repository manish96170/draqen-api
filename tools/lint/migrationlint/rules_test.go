package main

import "testing"

const (
	fExpand   = "20260301000000_x.sql"
	fContract = "20260301000000_x.contract.sql"
	fNotx     = "20260301000000_notx.sql"
)

func TestExpandRules(t *testing.T) {
	cases := []struct{ name, file, sql, want string }{
		{"drop", fExpand, "DROP TABLE t;", "expand-drop"},
		{"drop lower", fExpand, "drop table t;", "expand-drop"},
		{"drop mixed", fExpand, "DrOp TaBlE t;", "expand-drop"},
		{"drop split by comment", fExpand, "DROP/* x */TABLE t;", "expand-drop"},
		{"drop after create in one file", fExpand, "CREATE TABLE a (id int); DROP TABLE a;", "expand-drop"},
		{"drop after semicolon on one line", fExpand, "SELECT 1;DROP TABLE t;", "expand-drop"},
		{"alter drop column", fExpand, "ALTER TABLE t\nDROP\n COLUMN c;", "expand-drop"},
		{"alter drop default", fExpand, "ALTER TABLE t ALTER COLUMN c DROP DEFAULT;", "expand-drop"},
		{"drop policy", fExpand, "DROP POLICY p ON t;", "expand-drop"},
		{"drop in dollar body", fExpand, "CREATE FUNCTION f() RETURNS void LANGUAGE sql AS $$ DROP TABLE t; $$;", "function-body"},
		{"drop in dollar tag body", fExpand, "CREATE FUNCTION f() RETURNS void LANGUAGE sql AS $b$ DROP TABLE t; $b$;", "function-body"},
		{"drop inside do block", fExpand, "DO $$ BEGIN DROP TABLE t; END $$;", "unclassified"},
		{"rename column", fExpand, "ALTER TABLE t RENAME COLUMN a TO b;", "expand-rename"},
		{"rename table", fExpand, "ALTER TABLE t RENAME TO u;", "expand-rename"},
		{"type change", fExpand, "ALTER TABLE t ALTER COLUMN c TYPE int;", "expand-type-change"},
		{"type change set data", fExpand, "ALTER TABLE t ALTER c SET DATA TYPE smallint, ADD COLUMN d int;", "expand-type-change"},
		{"set not null", fExpand, "ALTER TABLE t ALTER COLUMN c SET NOT NULL;", "expand-not-null"},
		{"set not null spread", fExpand, "ALTER TABLE t ALTER COLUMN c SET\n/* c */ NOT\nNULL;", "expand-not-null"},
		{"truncate", fExpand, "TRUNCATE t;", "expand-truncate"},
		{"lock", fExpand, "LOCK TABLE t IN ACCESS EXCLUSIVE MODE;", "expand-lock"},
		{"plain index on old table", fExpand, "CREATE INDEX i ON t (a);", "expand-plain-index"},
		{"unique index on old table quoted", fExpand, `CREATE UNIQUE INDEX i ON "t" (a);`, "expand-plain-index"},
		{"delete all", fExpand, "DELETE FROM t;", "expand-unbounded-dml"},
		{"update all", fExpand, "UPDATE t SET a = 1;", "expand-unbounded-dml"},
		{"cte delete all", fExpand, "WITH d AS (DELETE FROM t RETURNING *) SELECT 1;", "expand-unbounded-dml"},
		{"volatile default", fExpand, "ALTER TABLE t ADD COLUMN c uuid DEFAULT gen_random_uuid();", "expand-volatile-default"},
		{"concurrently in tx file", fExpand, "CREATE INDEX CONCURRENTLY i ON t (a);", "concurrently-in-tx"},
		{"notx with ddl", fNotx, "ALTER TABLE t ADD COLUMN c int;", "notx-content"},
		{"begin", fExpand, "BEGIN; SELECT 1; COMMIT;", "tx-control,tx-control"},
		{"set role", fExpand, "SET ROLE draqen_owner;", "role-privilege"},
		{"set local session authorization", fExpand, "SET LOCAL SESSION AUTHORIZATION postgres;", "role-privilege"},
		{"superuser role", fExpand, "CREATE ROLE r SUPERUSER;", "role-privilege"},
		{"bypassrls role", fExpand, "ALTER ROLE r WITH BYPASSRLS;", "role-privilege"},
		{"grant role", fExpand, "GRANT neon_superuser TO draqen_app;", "grant-role"},
		{"disable rls", fExpand, "ALTER TABLE t DISABLE ROW LEVEL SECURITY;", "rls-disable"},
		{"no force rls", fExpand, "ALTER TABLE t NO FORCE ROW LEVEL SECURITY;", "rls-disable"},
		{"set_config call", fExpand, "SELECT set_config('row_security', 'off', false);", "unsafe-call"},
		{"set row_security", fExpand, "SET row_security = off;", "unclassified"},
		{"set search_path", fExpand, "SET search_path = evil;", "unclassified"},
		{"copy", fExpand, "COPY t FROM '/etc/passwd';", "unclassified"},
		{"select into", fExpand, "SELECT * INTO u FROM t;", "unclassified"},
		{"begin atomic", fExpand, "CREATE FUNCTION f() RETURNS int BEGIN ATOMIC SELECT 1; END;", "file"},
		{"meta command", fExpand, "\\i other.sql", "file"},
		{"unterminated string", fExpand, "SELECT 'x;", "file"},
	}
	for _, c := range cases {
		if got := rules(one(t, c.file, c.sql)); got != c.want {
			t.Errorf("%s: got %q, want %q", c.name, got, c.want)
		}
	}
}

func TestAllowedForms(t *testing.T) {
	cases := []struct{ name, file, sql string }{
		{"drop in comment", fExpand, "-- DROP TABLE t;\n/* DROP TABLE t; */ SELECT 1;"},
		{"drop in string", fExpand, "INSERT INTO t (a) VALUES ('DROP TABLE t; -- x');"},
		{"drop as quoted identifier", fExpand, `ALTER TABLE t ADD COLUMN "drop" int;`},
		{"function with a plain body", fExpand, "CREATE FUNCTION f() RETURNS int LANGUAGE sql AS $b$ SELECT 1 $b$; SELECT f();"},
		{"drop in down section", fExpand, "CREATE TABLE a (id int);\n-- +goose Down\nDROP TABLE a;"},
		{"escaped quote then drop word in string", fExpand, "SELECT 'it''s a DROP';"},
		{"index on new table", fExpand, "CREATE TABLE a (id int); CREATE INDEX i ON a (id);"},
		{"concurrent index", fNotx, "CREATE INDEX CONCURRENTLY IF NOT EXISTS i ON t (a);"},
		{"nullable add column", fExpand, "ALTER TABLE t ADD COLUMN c int DEFAULT 0;"},
		{"bounded update", fExpand, "UPDATE t SET a = 1 WHERE b = 2;"},
		{"upsert", fExpand, "INSERT INTO t (a) VALUES (1) ON CONFLICT (a) DO UPDATE SET a = 2;"},
		{"lock timeouts", fExpand, "SET lock_timeout = '3s'; SET statement_timeout = '30s';"},
		{"grant on table", fExpand, "GRANT SELECT ON t TO draqen_app;"},
		{"contract drops", fContract, "DROP TABLE t; ALTER TABLE u DROP COLUMN c;"},
	}
	for _, c := range cases {
		if got := rules(one(t, c.file, c.sql)); got != "" {
			t.Errorf("%s: unexpected findings %q", c.name, got)
		}
	}
}

func TestNotNullIsContractOnly(t *testing.T) {
	files := map[string]string{
		"m/20260101000000_t.sql":  "CREATE TABLE t (c int);",
		"m/20260301000000_nn.sql": "-- +module: m\n-- +phase: expand\n-- +backfilled: m@20260101000000\n-- +goose Up\nALTER TABLE t ALTER COLUMN c SET NOT NULL;",
	}
	if got := rules(lintTree(t, files)); got != "expand-not-null" {
		t.Errorf("a backfill marker must not allow SET NOT NULL in expand (ci-cd section 7): %q", got)
	}
	delete(files, "m/20260301000000_nn.sql")
	files["m/20260301000000_nn.contract.sql"] = "ALTER TABLE t ALTER COLUMN c SET NOT NULL;"
	if got := rules(lintTree(t, files)); got != "" {
		t.Errorf("a contract file may set NOT NULL: %q", got)
	}
	if got := rules(one(t, fExpand, "CREATE TABLE n (c int); ALTER TABLE n ALTER COLUMN c SET NOT NULL;")); got != "" {
		t.Errorf("a table created in the same file is empty: %q", got)
	}
}

func TestHeaderAndLayoutFindings(t *testing.T) {
	bad := map[string]string{
		"m/20260301000000_x.sql":                 "-- +module: n\n-- +phase: expand\n-- +goose Up\nSELECT 1;",
		"n/20260301000000_y.sql":                 "-- +module: n\n-- +phase: contract\n-- +goose Up\nSELECT 1;",
		"n/20260302000000_z.contract.sql":        "-- +module: n\n-- +phase: contract\n-- +goose Up\nDROP TABLE t;",
		"n/README.md":                            "x",
		"m/20260303000000_ok.sql":                "SELECT 1;",
		"platform/20260304000000_weird_name.SQL": "x",
	}
	fs := lintTree(t, bad)
	if got := rules(fs); got != "file,file,file,stray-file,stray-file" {
		t.Errorf("got %q (%v)", got, fs)
	}
}
