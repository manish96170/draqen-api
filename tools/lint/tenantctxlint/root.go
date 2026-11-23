package main

import (
	"go/ast"
	"go/types"

	"github.com/manish96170/draqen-api/tools/lint/typedkit"
)

// reach resolves the package variable an expression reaches into: the variable itself, a field or element of it, a pointer to it, a
// local alias of it, another package's exported variable, or the result of an accessor that returns one of them.
func (w *world) reach(e ast.Expr, k kctx, depth int) *pvar {
	if depth > 6 || e == nil {
		return nil
	}
	switch x := ast.Unparen(e).(type) {
	case *ast.Ident:
		if v, ok := objOf(k, x).(*types.Var); ok {
			if pv := w.vars[v]; pv != nil {
				return pv
			}
			return w.alias[v]
		}
	case *ast.SelectorExpr:
		if v, ok := k.p.Info.Uses[x.Sel].(*types.Var); ok && k.p.Info.Selections[x] == nil {
			return w.vars[v]
		}
		return w.reach(x.X, k, depth+1)
	case *ast.IndexExpr:
		return w.reach(x.X, k, depth+1)
	case *ast.SliceExpr:
		return w.reach(x.X, k, depth+1)
	case *ast.StarExpr:
		return w.reach(x.X, k, depth+1)
	case *ast.UnaryExpr:
		return w.reach(x.X, k, depth+1)
	case *ast.TypeAssertExpr:
		return w.reach(x.X, k, depth+1)
	case *ast.CallExpr:
		return w.accessor(x, k, depth)
	}
	return nil
}

func (w *world) accessor(x *ast.CallExpr, k kctx, depth int) *pvar {
	fn := typedkit.CalleeOf(k.p.Info, x.Fun)
	if fn == nil || w.funcs[fn.Origin()] == nil || w.funcs[fn.Origin()].decl.Body == nil {
		return nil
	}
	fd := w.funcs[fn.Origin()]
	var out *pvar
	ast.Inspect(fd.decl.Body, func(n ast.Node) bool {
		if r, ok := n.(*ast.ReturnStmt); ok && len(r.Results) == 1 && out == nil {
			out = w.reach(r.Results[0], fd.k, depth+1)
		}
		_, lit := n.(*ast.FuncLit)
		return !lit
	})
	return out
}

func refType(t types.Type) bool {
	if t == nil {
		return false
	}
	switch t.Underlying().(type) {
	case *types.Pointer, *types.Map, *types.Slice, *types.Chan, *types.Interface:
		return true
	}
	return false
}

// aliases records the local variables that hold a reference to package state (`m := table`, `p := &state`, `f := data.Set`).
func (w *world) aliases() {
	for round := 0; round < 3; round++ {
		for _, p := range w.tw.Pkgs {
			for _, f := range p.Files {
				k := kctx{p: p, f: f}
				ast.Inspect(f, func(n ast.Node) bool {
					switch x := n.(type) {
					case *ast.AssignStmt:
						if len(x.Lhs) == len(x.Rhs) {
							for i, l := range x.Lhs {
								w.bind(l, x.Rhs[i], k)
							}
						}
					case *ast.ValueSpec:
						if len(x.Values) == len(x.Names) {
							for i, id := range x.Names {
								w.bind(id, x.Values[i], k)
							}
						}
					case *ast.RangeStmt:
						if id, ok := x.Value.(*ast.Ident); ok {
							w.bind(id, x.X, k)
						}
					}
					return true
				})
			}
		}
	}
}

func (w *world) bind(l, r ast.Expr, k kctx) {
	id, ok := ast.Unparen(l).(*ast.Ident)
	if !ok {
		return
	}
	v, ok := objOf(k, id).(*types.Var)
	if !ok || w.vars[v] != nil || !refType(v.Type()) {
		return
	}
	if pv := w.reach(r, k, 0); pv != nil {
		w.alias[v] = pv
	}
}
