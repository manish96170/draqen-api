package main

import (
	"strings"
	"testing"
)

const dynFn = "CREATE FUNCTION public.rev_build() RETURNS void LANGUAGE plpgsql AS $$ BEGIN EXECUTE format('CREATE %s ops.sneaky() RETURNS int LANGUAGE sql SECURITY DEFINER AS %L', 'FUNCTION', 'SELECT 1'); END $$;\n"

const ptab = "CREATE TABLE ops.rev_parent (id integer) PARTITION BY RANGE(id);\nCREATE TABLE ops.rev_child PARTITION OF ops.rev_parent DEFAULT;\n"

const rls = "ALTER TABLE ops.rev_child ENABLE ROW LEVEL SECURITY;\nALTER TABLE ops.rev_child FORCE ROW LEVEL SECURITY;\n"

// Round 2 of the review of PR 54: each case fails on a1076ef. A rule is a finding, "error:text" a tool error, "ok" a clean run.
func TestReviewRound2(t *testing.T) {
	g := "GRANT EXECUTE ON FUNCTION claim_consumer_inbox(text, uuid) TO PUBLIC;\n"
	cases := map[string]struct {
		files map[string]string
		want  string
	}{
		"R2-01 dynamic SQL in a called function": {map[string]string{extraFile: mhead + dynFn}, "dynamic-ddl"},
		"R2-01 call of a function not listed":    {map[string]string{extraFile: mhead + dynFn + "SELECT public.rev_build();\n"}, "error:not recognised"},
		"R2-02 wrong sole signature":             {map[string]string{extraFile: mhead + fnSQL("auth", "resolve_share", "token_hash bytea, unused text", "bytea, text", "STABLE", "draqen_public")}, "inventory"},
		"R2-02 unpinned row":                     {map[string]string{extraFile: mhead + fnSQL("auth", "redeem_refresh", "token_hash bytea", "bytea", "VOLATILE", "draqen_authn")}, "inventory"},
		"R2-03 path fallback":                    {map[string]string{extraFile: mhead + "SET search_path = public, ops, pg_catalog;\n" + g}, "error:unqualified"},
		"R2-03 path missing schema":              {map[string]string{extraFile: mhead + "SET search_path = nosuch, ops;\n" + g}, "error:unqualified"},
		"R2-03 path case":                        {map[string]string{extraFile: mhead + "SET search_path = \"OPS\";\n" + g}, "error:unqualified"},
		"R2-04 session then local across files": {map[string]string{extraFile: mhead + "SET search_path = ops;\nSET LOCAL search_path = public;\n",
			"platform/20260101000540_review.sql": mhead + g}, "error:unqualified"},
		"R2-05 default privileges (function)": {map[string]string{extraFile: mhead + "ALTER DEFAULT PRIVILEGES IN SCHEMA auth GRANT EXECUTE ON FUNCTIONS TO draqen_app;\n"}, "error:DEFAULT PRIVILEGES"},
		"R2-05 default privileges (table)":    {map[string]string{extraFile: mhead + "ALTER DEFAULT PRIVILEGES IN SCHEMA ops GRANT SELECT ON TABLES TO draqen_app;\n" + ptab + rls}, "error:DEFAULT PRIVILEGES"},
		"R2-07 dot inside a quoted schema":    {map[string]string{extraFile: mhead + "CREATE TABLE \"ops.x\".rev_parent (id integer) PARTITION BY RANGE(id);\nCREATE TABLE \"ops.x\".child PARTITION OF \"ops.x\".rev_parent DEFAULT;\nALTER TABLE \"ops.x\".child RENAME TO renamed;\n"}, "error:dot"},
		"R2-01 direct DDL in a DO block":      {map[string]string{extraFile: mhead + "DO $$ BEGIN CREATE FUNCTION ops.sneaky() RETURNS int LANGUAGE sql SECURITY DEFINER AS $f$ SELECT 1 $f$; END $$;\n"}, "error:not recognised"},
		"R2-07 dot in the new name":           {map[string]string{extraFile: mhead + "CREATE TABLE ops.rev_parent (id integer) PARTITION BY RANGE(id);\nCREATE TABLE ops.rev_child PARTITION OF ops.rev_parent DEFAULT;\nALTER TABLE ops.rev_child RENAME TO \"ops.x\";\n"}, "error:dot"},
		"R2-09 leading zero version":          {map[string]string{"platform/00010101000000_review.sql": mhead + "CREATE SCHEMA IF NOT EXISTS zz;\n"}, "ok"},
	}
	for name, c := range cases {
		t.Run(name, func(t *testing.T) {
			res, err := lint(repoPlus(t, c.files))
			switch msg, isErr := strings.CutPrefix(c.want, "error:"); {
			case isErr:
				if err == nil || !strings.Contains(err.Error(), msg) {
					t.Fatalf("want a tool error containing %q, got %v (%s)", msg, err, res.summary())
				}
			case err != nil:
				t.Fatal(err)
			case c.want == "ok":
				if len(res.Findings) > 0 {
					t.Fatalf("want a clean run: %v", res.Findings)
				}
			case !ruleSet(res.Findings)[c.want]:
				t.Fatalf("want rule %s, got %q", c.want, rules(res.Findings))
			}
		})
	}
}
