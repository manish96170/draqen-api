package typedkit

import (
	"go/ast"
	"go/types"
	"strconv"
)

// CacheMember names the tenantcache member (Key, MustKey, Guard, IsErrorKey) that fun refers to, or "". Only the exact CachePath
// counts: aliased and dot imports resolve, a package of the same name elsewhere does not. A package that failed to load still
// carries its path, so the import is matched on its path rather than on the member's resolved object.
func (p *Pkg) CacheMember(f *ast.File, fun ast.Expr) string {
	switch x := ast.Unparen(fun).(type) {
	case *ast.SelectorExpr:
		if id, ok := x.X.(*ast.Ident); ok && p.PkgOf(id) == CachePath {
			return x.Sel.Name
		}
	case *ast.Ident:
		if o := p.Info.Uses[x]; o != nil {
			if o.Pkg() != nil && o.Pkg().Path() == CachePath && o.Parent() == o.Pkg().Scope() {
				return x.Name
			}
			return ""
		}
		if p.Info.Defs[x] == nil && DotImports(f)[CachePath] {
			return x.Name
		}
	}
	return ""
}

// PkgOf returns the import path an identifier names as a package, or "".
func (p *Pkg) PkgOf(id *ast.Ident) string {
	if pn, ok := p.Info.Uses[id].(*types.PkgName); ok && pn.Imported() != nil {
		return pn.Imported().Path()
	}
	return ""
}

// DotImports lists the paths a file dot-imports.
func DotImports(f *ast.File) map[string]bool {
	out := map[string]bool{}
	for _, s := range f.Imports {
		if s.Name != nil && s.Name.Name == "." {
			if p, err := strconv.Unquote(s.Path.Value); err == nil {
				out[p] = true
			}
		}
	}
	return out
}

// FileOf returns the file of p that contains pos.
func (p *Pkg) FileOf(w *World, pos int) *ast.File {
	for _, f := range p.Files {
		if int(f.FileStart) <= pos && pos <= int(f.FileEnd) {
			return f
		}
	}
	return nil
}
