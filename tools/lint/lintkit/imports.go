package lintkit

import (
	"go/ast"
	"go/parser"
	"go/token"
	"path"
	"path/filepath"
	"strconv"
	"strings"
)

// Parse parses root/rel with object resolution, so an Ident with a non-nil Obj is a declared local.
func Parse(root, rel string) (*token.FileSet, *ast.File, error) {
	fset := token.NewFileSet()
	f, err := parser.ParseFile(fset, filepath.Join(root, rel), nil, parser.ParseComments)
	return fset, f, err
}

// Imports maps the names a file imports packages under to their paths; Dot lists dot-imported paths.
type Imports struct {
	Names map[string]string
	Dot   []string
}

// ImportsOf reads the import declarations of f.
func ImportsOf(f *ast.File) Imports {
	im := Imports{Names: map[string]string{}}
	for _, s := range f.Imports {
		p, err := strconv.Unquote(s.Path.Value)
		if err != nil {
			continue
		}
		n := path.Base(p)
		if len(n) > 1 && n[0] == 'v' && strings.Trim(n[1:], "0123456789") == "" {
			n = path.Base(path.Dir(p))
		}
		if s.Name != nil {
			n = s.Name.Name
		}
		switch n {
		case "_":
		case ".":
			im.Dot = append(im.Dot, p)
		default:
			im.Names[n] = p
		}
	}
	return im
}

// Pkg returns the import path an identifier names, or "" when it is a declared local or no import.
func (im Imports) Pkg(id *ast.Ident) string {
	if id.Obj != nil {
		return ""
	}
	return im.Names[id.Name]
}

// Ref resolves a call or type reference to (package path, member): `pkg.Name` or a dot-imported `Name`.
// A dot-imported name is returned once per dot import so callers can test each path.
func (im Imports) Ref(e ast.Expr) (pkgs []string, name string) {
	switch x := e.(type) {
	case *ast.SelectorExpr:
		if id, ok := x.X.(*ast.Ident); ok {
			if p := im.Pkg(id); p != "" {
				return []string{p}, x.Sel.Name
			}
		}
	case *ast.Ident:
		if x.Obj == nil {
			return im.Dot, x.Name
		}
	}
	return nil, ""
}
