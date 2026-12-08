package bootest

import (
	"go/ast"
	"go/parser"
	"go/token"
	"testing"
)

// DeniedKeys are the variables no runtime may read: the owner DSN forms and the libpq variables, written out here and not taken from the
// implementation's own list, so removing a name from that list fails a test.
func DeniedKeys() []string {
	return []string{"DB_MIGRATE_DSN", "DB_MIGRATE_DSN_SSM", "DB_MIGRATE_DSN_SECRET_ARN",
		"PGHOST", "PGHOSTADDR", "PGPORT", "PGDATABASE", "PGUSER", "PGPASSWORD", "PGPASSFILE", "PGREQUIREAUTH", "PGCHANNELBINDING", "PGSERVICE",
		"PGSERVICEFILE", "PGOPTIONS", "PGAPPNAME", "PGSSLMODE", "PGSSLCERT", "PGSSLKEY", "PGSSLROOTCERT", "PGSSLCERTMODE", "PGSSLPASSWORD",
		"PGTARGETSESSIONATTRS", "PGCONNECT_TIMEOUT", "PGZZ_UNLISTED"}
}

// AssertRunEnvDenies sets every denied variable in the real process environment and requires the getenv a main hands to run to hide each
// of them while still passing an ordinary variable.
func AssertRunEnvDenies(t *testing.T, getenv func(string) string) {
	t.Helper()
	for _, k := range DeniedKeys() {
		t.Setenv(k, "owner-secret")
	}
	t.Setenv("HTTP_ADDR", ":9")
	for _, k := range DeniedKeys() {
		if v := getenv(k); v != "" {
			t.Errorf("the runtime getenv returns %s", k)
		}
	}
	if getenv("HTTP_ADDR") != ":9" {
		t.Error("the runtime getenv must pass ordinary variables")
	}
}

// AssertPlanLookupDenies builds a plan with a lookup that is clean while the plan is built (the plan refuses the variables) and leaks every
// denied variable once leak is set, then requires the Plan.Options.Lookup itself to hide them: a plan that did not filter would return them.
func AssertPlanLookupDenies(t *testing.T, build func(lookup func(string) (string, bool)) func(string) (string, bool), leak *bool, base func(string) (string, bool)) {
	t.Helper()
	denied := map[string]bool{}
	for _, k := range DeniedKeys() {
		denied[k] = true
	}
	options := build(func(k string) (string, bool) {
		if *leak && denied[k] {
			return "owner-secret", true
		}
		return base(k)
	})
	*leak = true
	for _, k := range DeniedKeys() {
		if v, ok := options(k); ok || v != "" {
			t.Errorf("Plan.Options.Lookup returns %s", k)
		}
	}
	if v, ok := options("DB_APP_DSN"); !ok || v == "" {
		t.Error("Plan.Options.Lookup must pass ordinary variables")
	}
}

// AssertMainRunsWithRunEnv parses a main.go and requires its main function to call run with the result of runEnv: the call itself is not
// reachable from a test, so this is what stops a main from handing os.Getenv to run.
func AssertMainRunsWithRunEnv(t *testing.T, mainFile string) {
	t.Helper()
	f, err := parser.ParseFile(token.NewFileSet(), mainFile, nil, 0)
	if err != nil {
		t.Fatal(err)
	}
	found := false
	ast.Inspect(f, func(n ast.Node) bool {
		fn, ok := n.(*ast.FuncDecl)
		if !ok || fn.Name.Name != "main" {
			return true
		}
		ast.Inspect(fn, func(n ast.Node) bool {
			if c, ok := n.(*ast.CallExpr); ok && isIdent(c.Fun, "run") {
				found = true
				if !hasRunEnvArg(c) {
					t.Errorf("%s: main calls run without runEnv(plan)", mainFile)
				}
			}
			return true
		})
		return false
	})
	if !found {
		t.Errorf("%s: main has no call to run", mainFile)
	}
}

func isIdent(e ast.Expr, name string) bool { i, ok := e.(*ast.Ident); return ok && i.Name == name }

func hasRunEnvArg(c *ast.CallExpr) bool {
	for _, a := range c.Args {
		if ac, ok := a.(*ast.CallExpr); ok && isIdent(ac.Fun, "runEnv") {
			return true
		}
	}
	return false
}
