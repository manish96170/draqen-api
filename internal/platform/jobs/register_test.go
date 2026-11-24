package jobs

import (
	"context"
	"go/ast"
	"go/parser"
	"go/token"
	"os"
	"strings"
	"testing"
)

func TestRegistryLookupAndRefusals(t *testing.T) {
	r := NewRegistry()
	h := func(context.Context, Run) error { return nil }
	r.Register("a.b", h)
	if r.Sealed() {
		t.Fatal("new registry is sealed")
	}
	if _, ok := r.Lookup("a.b"); !ok {
		t.Fatal("registered kind not found")
	}
	if _, ok := r.Lookup("a.c"); ok {
		t.Fatal("unknown kind found")
	}
	for name, f := range map[string]func(){
		"duplicate": func() { r.Register("a.b", h) },
		"empty":     func() { r.Register("", h) },
		"nil":       func() { r.Register("x.y", nil) },
		"sealed":    func() { r.Seal(); r.Register("x.z", h) },
	} {
		func() {
			defer func() {
				if recover() == nil {
					t.Errorf("%s registration did not panic", name)
				}
			}()
			f()
		}()
	}
}

// M04: there is no process-wide registry to mutate; registration goes through an explicit Reg that bootstrap seals.
func TestNoPackageLevelRegistry(t *testing.T) {
	fset := token.NewFileSet()
	pkgs, err := parser.ParseDir(fset, ".", func(fi os.FileInfo) bool { return !strings.HasSuffix(fi.Name(), "_test.go") }, 0)
	if err != nil {
		t.Fatal(err)
	}
	for _, p := range pkgs {
		for name, f := range p.Files {
			for _, d := range f.Decls {
				if g, ok := d.(*ast.GenDecl); ok && g.Tok == token.VAR {
					for _, sp := range g.Specs {
						v := sp.(*ast.ValueSpec)
						if v.Names[0].Name != "_" && mentionsRegistry(v) {
							t.Errorf("%s: package-level registry %s (mutable global state)", name, v.Names[0].Name)
						}
					}
				}
				if fd, ok := d.(*ast.FuncDecl); ok && fd.Recv == nil && (fd.Name.Name == "Register" || fd.Name.Name == "Default") {
					t.Errorf("%s: package-level %s function reintroduces a global registry", name, fd.Name.Name)
				}
			}
		}
	}
}

func mentionsRegistry(v *ast.ValueSpec) (found bool) {
	ast.Inspect(v, func(n ast.Node) bool {
		if id, ok := n.(*ast.Ident); ok && (id.Name == "Reg" || id.Name == "NewRegistry") {
			found = true
		}
		return true
	})
	return found
}
