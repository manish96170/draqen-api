package testkit

import (
	"go/ast"
	"go/parser"
	"go/token"
	"os"
	"path/filepath"
	"regexp"
	"strings"
	"testing"
)

// notFaked lists interfaces that need no fake: db.Querier is satisfied by *Tx, and the rest are consumed, not provided, by other units.
var notFaked = map[string]string{
	"db.Prober":         "satisfied by *DB",
	"sqlb.Fragment":     "satisfied by Fragment",
	"events.Unit":       "concrete type",
	"idempotency.Store": "",
}

// TestEveryPlatformInterfaceHasAFake fails when an interface declared in internal/platform/*/iface.go has no `_ pkg.Name = ...` assertion in testkit.
func TestEveryPlatformInterfaceHasAFake(t *testing.T) {
	var src strings.Builder
	files, _ := filepath.Glob("*.go")
	for _, f := range files {
		if !strings.HasSuffix(f, "_test.go") {
			b, _ := os.ReadFile(f)
			src.Write(b)
		}
	}
	ifaces, _ := filepath.Glob("../*/iface.go")
	for _, f := range ifaces {
		pkg := filepath.Base(filepath.Dir(f))
		file, err := parser.ParseFile(token.NewFileSet(), f, nil, 0)
		if err != nil {
			t.Fatal(err)
		}
		for _, d := range file.Decls {
			g, ok := d.(*ast.GenDecl)
			if !ok {
				continue
			}
			for _, sp := range g.Specs {
				ts, ok := sp.(*ast.TypeSpec)
				if !ok {
					continue
				}
				if _, isI := ts.Type.(*ast.InterfaceType); !isI || !ts.Name.IsExported() {
					continue
				}
				name := pkg + "." + ts.Name.Name
				if _, skip := notFaked[name]; skip {
					continue
				}
				if !regexp.MustCompile(`_\s+` + regexp.QuoteMeta(name) + `\s+=`).MatchString(src.String()) {
					t.Errorf("no compile-time fake assertion for %s", name)
				}
			}
		}
	}
}
