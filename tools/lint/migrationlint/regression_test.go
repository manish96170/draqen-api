package main

import (
	"strings"
	"testing"
)

func TestRegressionUnsafeSQL(t *testing.T) {
	cases := map[string]string{
		"function_executes_drop":                   `CREATE FUNCTION f() RETURNS void LANGUAGE plpgsql AS $$ BEGIN EXECUTE 'DROP TABLE t'; END $$; SELECT f();`,
		"quoted_builtin_set_config":                `SELECT pg_catalog."set_config"('row_security','off',false);`,
		"role_implicit_privileged_membership":      `CREATE ROLE draqen_app LOGIN IN ROLE neon_superuser;`,
		"alter_existing_fk_without_not_valid":      `ALTER TABLE t ADD CONSTRAINT f FOREIGN KEY (x) REFERENCES r(id);`,
		"plain_index_masked_by_conditional_create": `CREATE TABLE IF NOT EXISTS t (id int); CREATE INDEX i ON t(id);`,
		"infinite_statement_timeout":               `SET statement_timeout = 0;`,
	}
	for name, sql := range cases {
		t.Run(name, func(t *testing.T) {
			if f := one(t, fExpand, sql); len(f) == 0 {
				t.Errorf("unsafe SQL accepted: %s", sql)
			}
		})
	}
}

func TestRegressionDuplicateVersion(t *testing.T) {
	f := lintTree(t, map[string]string{"m/20260101000000_a.sql": "SELECT 1;", "m/20260101000000_b.sql": "SELECT 2;"})
	if len(f) == 0 {
		t.Error("lint accepts duplicate versions rejected by runner")
	}
}

func TestRegressionRequiredBypasses(t *testing.T) {
	cases := map[string]string{
		"comment_case_drop": `AlTeR TABLE t DrOp /*x*/ CoLuMn "column";`,
		"set_not_null":      `ALTER TABLE t ALTER COLUMN "A" SET/*x*/ NOT NULL;`,
		"index":             `CREATE UNIQUE INDEX i ON "T" (id);`,
		"rewrite":           `ALTER TABLE t ALTER COLUMN c SET DATA TYPE varchar(1);`,
		"multistatement":    `SELECT '; DROP TABLE x'; DROP TABLE t;`,
		"dollar_do":         `DO $tag$ BEGIN EXECUTE 'DROP TABLE t'; END $tag$;`,
		"execute":           `EXECUTE stmt;`,
	}
	for name, sql := range cases {
		t.Run(name, func(t *testing.T) {
			if len(one(t, fExpand, sql)) == 0 {
				t.Errorf("not rejected: %s", sql)
			}
		})
	}
}

func TestRegressionTenantAssertions(t *testing.T) {
	cases := map[string]string{
		"superkey_not_unique_pair": `CREATE TABLE t (workspace_id uuid, id uuid, extra uuid, UNIQUE(workspace_id,id,extra)); ALTER TABLE t ENABLE ROW LEVEL SECURITY; ALTER TABLE t FORCE ROW LEVEL SECURITY; CREATE POLICY p ON t USING (workspace_id IS NOT NULL);`,
		"true_policy":              `CREATE TABLE t (workspace_id uuid, id uuid, UNIQUE(workspace_id,id)); ALTER TABLE t ENABLE ROW LEVEL SECURITY; ALTER TABLE t FORCE ROW LEVEL SECURITY; CREATE POLICY p ON t USING (workspace_id IS NULL OR true);`,
		"create_table_as":          `CREATE TABLE t AS SELECT workspace_id, id FROM existing_t;`,
		"mismatched_fk_columns":    `CREATE TABLE parent (workspace_id uuid, id uuid, UNIQUE(workspace_id,id), UNIQUE(id,workspace_id)); ALTER TABLE parent ENABLE ROW LEVEL SECURITY; ALTER TABLE parent FORCE ROW LEVEL SECURITY; CREATE POLICY p ON parent USING (workspace_id IS NOT NULL); CREATE TABLE child (workspace_id uuid, id uuid, parent_id uuid, UNIQUE(workspace_id,id), FOREIGN KEY(workspace_id,parent_id) REFERENCES parent(id,workspace_id)); ALTER TABLE child ENABLE ROW LEVEL SECURITY; ALTER TABLE child FORCE ROW LEVEL SECURITY; CREATE POLICY p ON child USING (workspace_id IS NOT NULL);`,
	}
	for name, sql := range cases {
		t.Run(name, func(t *testing.T) {
			if f := one(t, fExpand, sql); len(f) == 0 {
				t.Errorf("invalid tenant table accepted: %s", sql)
			}
		})
	}
}

func TestRegressionDec1Roles(t *testing.T) {
	for _, sql := range []string{`GRANT draqen_app TO draqen_worker;`, `GRANT draqen_app TO draqen_system;`} {
		got := rules(one(t, fExpand, sql))
		if strings.Contains(got, "grant-role") {
			t.Errorf("DEC-1 role membership rejected: %s: %s", sql, got)
		}
	}
}
