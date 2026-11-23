package main

import (
	"go/ast"
)

// root resolves the package-level variable an expression writes through: the variable, a field or element of it, a pointer
// to it, a local alias of it, or another package's exported variable.
func (w *writer) root(e ast.Expr) *pvar {
	for {
		switch x := e.(type) {
		case *ast.ParenExpr:
			e = x.X
		case *ast.StarExpr:
			e = x.X
		case *ast.IndexExpr:
			e = x.X
		case *ast.IndexListExpr:
			e = x.X
		case *ast.SliceExpr:
			e = x.X
		case *ast.TypeAssertExpr:
			e = x.X
		case *ast.UnaryExpr:
			e = x.X
		case *ast.SelectorExpr:
			if id, ok := x.X.(*ast.Ident); ok && w.u.im.Pkg(id) != "" {
				if fp := w.pkgs[w.u.im.Pkg(id)]; fp != nil {
					return fp.vars[x.Sel.Name]
				}
				return nil
			}
			e = x.X
		case *ast.Ident:
			return w.ident(x)
		case *ast.CallExpr:
			return w.accessor(x)
		default:
			return nil
		}
	}
}

// accessor resolves a call of a function whose body only returns a package-level variable (`func Cache() M { return cache }`).
func (w *writer) accessor(x *ast.CallExpr) *pvar {
	switch f := ast.Unparen(x.Fun).(type) {
	case *ast.Ident:
		return w.p.acc[f.Name]
	case *ast.SelectorExpr:
		if id, ok := f.X.(*ast.Ident); ok && w.u.im.Pkg(id) != "" {
			if fp := w.pkgs[w.u.im.Pkg(id)]; fp != nil {
				return fp.acc[f.Sel.Name]
			}
			return nil
		}
		return w.p.acc[f.Sel.Name]
	}
	return nil
}

// target is root for the left side of an assignment: rebinding a local alias (`m = other`) writes nothing.
func (w *writer) target(e ast.Expr) *pvar {
	if id, ok := ast.Unparen(e).(*ast.Ident); ok && id.Obj != nil && w.alias[id.Obj] != nil {
		return nil
	}
	return w.root(e)
}

func (w *writer) ident(x *ast.Ident) *pvar {
	if x.Name == "_" || w.u.im.Pkg(x) != "" {
		return nil
	}
	if o := x.Obj; o != nil {
		if v := w.alias[o]; v != nil {
			return v
		}
		if vs, ok := o.Decl.(*ast.ValueSpec); ok && w.p.specs[vs] {
			return w.p.vars[x.Name]
		}
		return nil
	}
	if v := w.p.vars[x.Name]; v != nil {
		return v
	}
	for _, d := range w.u.im.Dot {
		if fp := w.pkgs[d]; fp != nil && fp.vars[x.Name] != nil {
			return fp.vars[x.Name]
		}
	}
	return nil
}
