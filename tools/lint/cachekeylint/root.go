package main

import (
	"go/ast"
	"go/types"
)

func pkgLevel(v *types.Var) bool {
	return v.Pkg() != nil && v.Parent() == v.Pkg().Scope()
}

// rootVar returns the package variable or struct field a map expression is held in (through aliases, parameters, accessor
// functions, elements and pointers), or nil for a map that is built and used locally.
func (w *world) rootVar(e ast.Expr, k kctx, depth int) types.Object {
	if depth > 8 || e == nil {
		return nil
	}
	switch x := ast.Unparen(e).(type) {
	case *ast.Ident:
		v, _ := objOf(k, x).(*types.Var)
		switch {
		case v == nil:
		case pkgLevel(v):
			return v
		default:
			return w.localRoot(v, depth)
		}
	case *ast.SelectorExpr:
		if s := k.p.Info.Selections[x]; s != nil {
			v, ok := s.Obj().(*types.Var)
			if !ok || s.Kind() != types.FieldVal {
				return nil
			}
			if w.rootVar(x.X, k, depth+1) != nil {
				return v.Origin()
			}
			return nil
		}
		if v, ok := k.p.Info.Uses[x.Sel].(*types.Var); ok && pkgLevel(v) {
			return v
		}
	case *ast.IndexExpr:
		return w.rootVar(x.X, k, depth+1)
	case *ast.SliceExpr:
		return w.rootVar(x.X, k, depth+1)
	case *ast.StarExpr:
		return w.rootVar(x.X, k, depth+1)
	case *ast.UnaryExpr:
		return w.rootVar(x.X, k, depth+1)
	case *ast.CallExpr:
		return w.callRoot(x, k, depth)
	}
	return nil
}

func (w *world) localRoot(v *types.Var, depth int) types.Object {
	for _, a := range w.assigns[v] {
		if r := w.rootVar(a.e, a.k, depth+1); r != nil {
			return r
		}
	}
	if pr, ok := w.params[v]; ok {
		for _, s := range w.sites[pr.fn] {
			if pr.idx < len(s.call.Args) {
				if r := w.rootVar(s.call.Args[pr.idx], s.k, depth+1); r != nil {
					return r
				}
			}
		}
	}
	return nil
}

func (w *world) callRoot(x *ast.CallExpr, k kctx, depth int) types.Object {
	fn, _ := callee(k.p.Info, x.Fun)
	if fn == nil || w.funcs[fn.Origin()] == nil || w.funcs[fn.Origin()].decl.Body == nil {
		return nil
	}
	fi := w.funcs[fn.Origin()]
	var out types.Object
	ast.Inspect(fi.decl.Body, func(n ast.Node) bool {
		if r, ok := n.(*ast.ReturnStmt); ok && len(r.Results) == 1 && out == nil {
			out = w.rootVar(r.Results[0], fi.k, depth+1)
		}
		_, lit := n.(*ast.FuncLit)
		return !lit
	})
	return out
}
