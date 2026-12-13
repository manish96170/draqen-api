package testkit

import (
	"go/ast"
	"go/parser"
	"go/token"
	"os"
	"path/filepath"
	"strings"
	"testing"
)

// notFaked lists interfaces that need no fake, each with the reason.
var notFaked = map[string]string{
	"db.Prober":          "satisfied by *DB",
	"sqlb.Fragment":      "satisfied by Fragment",
	"events.Unit":        "concrete type",
	"visibility.Layer":   "string type",
	"conformance.T":      "the *testing.T subset the conformance suites use; *testing.T satisfies it",
	"migrate.Backend":    "the database seam of the migrate Lambda actions; the migrate and cmd/lambda tests carry their own recording fakes, and the production backend is exercised on PostgreSQL",
	"ratelimit.Reserver": "additive capability next to Store that a caller asserts for; only *PgStore implements it",
}

func parseDir(t *testing.T, dir string, skip func(string) bool) []*ast.File {
	t.Helper()
	var out []*ast.File
	names, _ := filepath.Glob(filepath.Join(dir, "*.go"))
	for _, n := range names {
		if skip(n) {
			continue
		}
		f, err := parser.ParseFile(token.NewFileSet(), n, nil, 0)
		if err != nil {
			t.Fatal(err)
		}
		out = append(out, f)
	}
	return out
}

// interfaces returns "pkg.Name" for every exported interface type declared in the files of a package.
func interfaces(pkg string, files []*ast.File) []string {
	var out []string
	for _, f := range files {
		for _, d := range f.Decls {
			g, ok := d.(*ast.GenDecl)
			if !ok {
				continue
			}
			for _, sp := range g.Specs {
				if ts, ok := sp.(*ast.TypeSpec); ok && ts.Name.IsExported() {
					if _, isI := ts.Type.(*ast.InterfaceType); isI {
						out = append(out, pkg+"."+ts.Name.Name)
					}
				}
			}
		}
	}
	return out
}

// assertions returns "pkg.Name" for every typed `var _ pkg.Name = ...` declaration (comments and strings never count).
func assertions(files []*ast.File) map[string]bool {
	out := map[string]bool{}
	for _, f := range files {
		for _, d := range f.Decls {
			g, ok := d.(*ast.GenDecl)
			if !ok || g.Tok != token.VAR {
				continue
			}
			for _, sp := range g.Specs {
				vs := sp.(*ast.ValueSpec)
				sel, ok := vs.Type.(*ast.SelectorExpr)
				if ok && len(vs.Names) == 1 && vs.Names[0].Name == "_" {
					if id, ok := sel.X.(*ast.Ident); ok {
						out[id.Name+"."+sel.Sel.Name] = true
					}
				}
			}
		}
	}
	return out
}

func missing(all []string, have map[string]bool, exempt map[string]string) []string {
	var out []string
	for _, n := range all {
		if _, ok := exempt[n]; !ok && !have[n] {
			out = append(out, n)
		}
	}
	return out
}

func notTest(n string) bool { return strings.HasSuffix(n, "_test.go") }

func TestEveryPlatformInterfaceHasAFake(t *testing.T) {
	for n, why := range notFaked {
		if why == "" {
			t.Errorf("exemption %s needs a reason", n)
		}
	}
	var all []string
	dirs, _ := filepath.Glob("../*")
	nested, _ := filepath.Glob("../ports/*")
	dirs = append(dirs, nested...)
	for _, d := range dirs {
		if fi, err := os.Stat(d); err != nil || !fi.IsDir() || filepath.Base(d) == "testkit" {
			continue
		}
		all = append(all, interfaces(filepath.Base(d), parseDir(t, d, notTest))...)
	}
	if len(all) < 25 {
		t.Fatalf("scan found only %d interfaces", len(all))
	}
	for _, n := range missing(all, assertions(parseDir(t, ".", notTest)), notFaked) {
		t.Errorf("no compile-time fake assertion for %s", n)
	}
}

func TestInventoryScannerIgnoresCommentsAndStringsAndFlagsMissing(t *testing.T) {
	src := `package x
// var _ idempotency.Store = (*Fake)(nil)
var s = "var _ events.Emitter = nil"
var _ clock.Clock = (*C)(nil)
`
	f, err := parser.ParseFile(token.NewFileSet(), "x.go", src, parser.ParseComments)
	if err != nil {
		t.Fatal(err)
	}
	have := assertions([]*ast.File{f})
	got := missing([]string{"clock.Clock", "idempotency.Store", "events.Emitter"}, have, nil)
	if len(got) != 2 || got[0] != "idempotency.Store" || got[1] != "events.Emitter" {
		t.Fatalf("missing=%v", got)
	}
}
