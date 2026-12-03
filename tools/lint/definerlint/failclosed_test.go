package main

import (
	"os"
	"os/exec"
	"path/filepath"
	"strings"
	"testing"

	"github.com/manish96170/draqen-api/internal/platform/migrate/sqlscan"
)

func tree(t *testing.T, files map[string]string) string {
	t.Helper()
	root := t.TempDir()
	dir := filepath.Join(root, "db", "migrations")
	files["modules.yaml"] = "modules:\n- {name: platform, depends: []}\n"
	for p, c := range files {
		if err := os.MkdirAll(filepath.Dir(filepath.Join(dir, p)), 0o750); err != nil {
			t.Fatal(err)
		}
		if err := os.WriteFile(filepath.Join(dir, p), []byte(c), 0o600); err != nil {
			t.Fatal(err)
		}
	}
	return root
}

const head = "-- +module: platform\n-- +phase: expand\n-- +goose Up\n"

func TestFailsClosed(t *testing.T) {
	cases := map[string]struct {
		files map[string]string
		msg   string
	}{
		"unterminated quote": {map[string]string{"platform/20260101000900_a.sql": head + "SELECT 'oops;\n"}, "sqlscan"},
		"bad header":         {map[string]string{"platform/20260101000900_a.sql": "-- +module: other\n-- +phase: expand\n-- +goose Up\nSELECT 1;\n"}, "module"},
		"stray file":         {map[string]string{"platform/notes.txt": "x"}, "only .sql"},
		"empty tree":         {map[string]string{}, "no migration file"},
		"no definer at all":  {map[string]string{"platform/20260101000900_a.sql": head + "CREATE TABLE t (id int);\n"}, "no SECURITY DEFINER"},
	}
	for name, c := range cases {
		t.Run(name, func(t *testing.T) {
			res, err := lint(tree(t, c.files))
			if err == nil || !strings.Contains(err.Error(), c.msg) {
				t.Fatalf("want a tool error containing %q, got %v (%s)", c.msg, err, res.summary())
			}
		})
	}
}

func TestUnreadableDefinerIsAnError(t *testing.T) {
	for _, src := range []string{
		"SET ROLE definer;",
		"CREATE FUNCTION f RETURNS int SECURITY DEFINER;",
		"CREATE FUNCTION ops.f(a int RETURNS int LANGUAGE sql SECURITY DEFINER AS $$ SELECT 1 $$;",
	} {
		res, err := sqlscan.Scan(src)
		if err != nil {
			t.Fatal(err)
		}
		for i := range res.Stmts {
			res.Stmts[i].Section = "up"
		}
		if _, err := analyse([]srcFile{{"x.sql", res.Stmts}}, false); err == nil {
			t.Errorf("%q: want a tool error", src)
		}
	}
}

// TestExitCodes runs the real command: 1 on findings, 2 on a tool error, 0 and the accounting line on a clean tree.
func TestExitCodes(t *testing.T) {
	if os.Getenv("DEFINERLINT_RUN") == "1" {
		os.Args = []string{"definerlint", "-root", os.Getenv("DEFINERLINT_ROOT")}
		main()
		return
	}
	bad := head + "CREATE FUNCTION ops.sneaky() RETURNS int LANGUAGE sql SECURITY DEFINER AS $$ SELECT 1 $$;\n"
	for _, c := range []struct {
		root string
		code int
		out  string
	}{
		{repoRoot, 0, "analysed"},
		{tree(t, map[string]string{"platform/20260101000900_a.sql": bad}), 1, "inventory"},
		{tree(t, map[string]string{}), 2, "INCOMPLETE"},
	} {
		cmd := exec.Command(os.Args[0], "-test.run=TestExitCodes")
		cmd.Env = append(os.Environ(), "DEFINERLINT_RUN=1", "DEFINERLINT_ROOT="+c.root)
		out, _ := cmd.CombinedOutput()
		code := 0
		if cmd.ProcessState != nil {
			code = cmd.ProcessState.ExitCode()
		}
		if code != c.code || !strings.Contains(string(out), c.out) {
			t.Errorf("root %s: exit %d (want %d), output %q", c.root, code, c.code, out)
		}
	}
}
