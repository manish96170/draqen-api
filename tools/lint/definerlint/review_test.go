package main

import (
	"io/fs"
	"os"
	"path/filepath"
	"strings"
	"testing"
)

const mhead = "-- +module: platform\n-- +phase: expand\n-- +goose Up\n"

// repoPlus copies the real migration tree and adds files, so each case is judged against the shipped inventory.
func repoPlus(t *testing.T, extra map[string]string) string {
	t.Helper()
	root := t.TempDir()
	src := filepath.Join(repoRoot, "db", "migrations")
	err := filepath.WalkDir(src, func(p string, d fs.DirEntry, err error) error {
		if err != nil || d.IsDir() {
			return err
		}
		rel, _ := filepath.Rel(src, p)
		b, err := os.ReadFile(p)
		if err != nil {
			return err
		}
		return put(root, rel, string(b))
	})
	if err != nil {
		t.Fatal(err)
	}
	for p, c := range extra {
		if err := put(root, p, c); err != nil {
			t.Fatal(err)
		}
	}
	return root
}

func put(root, rel, content string) error {
	p := filepath.Join(root, "db", "migrations", rel)
	if err := os.MkdirAll(filepath.Dir(p), 0o750); err != nil {
		return err
	}
	return os.WriteFile(p, []byte(content), 0o600)
}

const extraFile = "platform/20260101000530_review.sql"

// fnSQL is a complete, otherwise valid definer function so that only the point under test is wrong.
func fnSQL(schema, name, args, sig, vol, grantee string) string {
	return "CREATE SCHEMA IF NOT EXISTS " + schema + ";\nCREATE FUNCTION " + schema + "." + name + "(" + args + ") RETURNS boolean LANGUAGE sql " + vol +
		" SECURITY DEFINER SET search_path = pg_catalog, pg_temp AS $$ SELECT true $$;\nREVOKE ALL ON FUNCTION " + schema + "." + name + "(" + sig +
		") FROM PUBLIC;\nGRANT EXECUTE ON FUNCTION " + schema + "." + name + "(" + sig + ") TO " + grantee + ";\nALTER FUNCTION " + schema + "." + name +
		"(" + sig + ") OWNER TO draqen_definer;\n"
}

// Each case is a finding of the review of PR 54; the tool must report the rule (or fail with a tool error).
func TestReviewFindings(t *testing.T) {
	cases := map[string]struct {
		files map[string]string
		rule  string // a finding rule, or "error:text" for a tool error
	}{
		"U59-01 dynamic format":     {map[string]string{extraFile: mhead + "DO $$ BEGIN EXECUTE format('CREATE %s ops.sneaky() RETURNS int LANGUAGE sql SECURITY DEFINER AS %L', 'FUNCTION', 'SELECT 1'); END $$;\n"}, "error:not recognised"},
		"U59-02 quoted schema":      {map[string]string{extraFile: mhead + fnSQL(`"OPS"`, "claim_consumer_inbox", "p_consumer text, p_event uuid", "text, uuid", "VOLATILE", "draqen_app")}, "inventory"},
		"U59-03 planned overload":   {map[string]string{extraFile: mhead + fnSQL("auth", "resolve_share", "token_hash bytea", "bytea", "STABLE", "draqen_public") + strings.SplitN(fnSQL("auth", "resolve_share", "token_hash bytea, unused text", "bytea, text", "STABLE", "draqen_public"), "\n", 2)[1]}, "inventory"},
		"U59-04 workspace name":     {map[string]string{extraFile: mhead + fnSQL("auth", "redeem_voucher_by_id", "voucher_id text, p_workspace_uuid uuid", "text, uuid", "VOLATILE", "draqen_app")}, "workspace-arg"},
		"U59-05 renamed partition":  {map[string]string{extraFile: mhead + "CREATE TABLE ops.rev_parent (id integer) PARTITION BY RANGE(id);\nCREATE TABLE ops.rev_child PARTITION OF ops.rev_parent DEFAULT;\nALTER TABLE ops.rev_child RENAME TO rev_renamed;\nCREATE TABLE ops.rev_child (id integer);\nALTER TABLE ops.rev_child ENABLE ROW LEVEL SECURITY;\nALTER TABLE ops.rev_child FORCE ROW LEVEL SECURITY;\n"}, "partition-rls"},
		"U59-06 bulk tables":        {map[string]string{extraFile: mhead + "CREATE TABLE ops.rev_parent (id integer) PARTITION BY RANGE(id);\nGRANT SELECT ON ALL TABLES IN SCHEMA ops TO draqen_app;\nCREATE TABLE ops.rev_child PARTITION OF ops.rev_parent DEFAULT;\nALTER TABLE ops.rev_child ENABLE ROW LEVEL SECURITY;\nALTER TABLE ops.rev_child FORCE ROW LEVEL SECURITY;\n"}, "partition-grants"},
		"U59-07 bulk functions":     {map[string]string{extraFile: mhead + "GRANT EXECUTE ON ALL FUNCTIONS IN SCHEMA public, ops TO PUBLIC;\n"}, "public-execute"},
		"U59-08 duplicate version":  {map[string]string{"platform/20260101000530_a.sql": mhead + "SELECT 1;\n", "platform/20260101000530_z.sql": mhead + "SELECT 2;\n"}, "error:duplicate version"},
		"U59-08 unknown module dir": {map[string]string{"unknown/20260101000530_a.sql": mhead + "SELECT 1;\n"}, "error:not a module"},
		"U59-11 unqualified alter":  {map[string]string{extraFile: mhead + "SET search_path = ops, pg_catalog;\nALTER FUNCTION claim_consumer_inbox(text, uuid) SECURITY INVOKER;\n"}, "error:unqualified"},
		"U59-12 immutable":          {map[string]string{extraFile: mhead + fnSQL("auth", "resolve_share", "token_hash bytea", "bytea", "IMMUTABLE", "draqen_public")}, "volatility"},
	}
	for name, c := range cases {
		t.Run(name, func(t *testing.T) {
			res, err := lint(repoPlus(t, c.files))
			if msg, isErr := strings.CutPrefix(c.rule, "error:"); isErr {
				if err == nil || !strings.Contains(err.Error(), msg) {
					t.Fatalf("want a tool error containing %q, got %v (%s)", msg, err, res.summary())
				}
				return
			}
			if err != nil {
				t.Fatal(err)
			}
			if !ruleSet(res.Findings)[c.rule] {
				t.Fatalf("want rule %s, got %q\n%s", c.rule, rules(res.Findings), res.summary())
			}
		})
	}
}
