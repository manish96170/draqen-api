package main

import (
	"go/ast"
	"go/types"

	"github.com/manish96170/draqen-api/tools/lint/typedkit"
)

// relevance marks the declared functions that can reach the transaction: they run a statement or the allocation, call the function
// values or unresolvable interface methods that receive it, or call a function that does. Only those are followed during the walk.
func (w *world) relevance() {
	edges := map[*types.Func][]*types.Func{}
	for fn, d := range w.funcs {
		ast.Inspect(d.fd.Body, func(n ast.Node) bool {
			if id, isID := n.(*ast.Ident); isID {
				if o, _ := d.p.Info.Uses[id].(*types.Func); o != nil && (w.isSync(o) || w.stmtMethod(o)) {
					w.rel[fn] = true
				}
				return true
			}
			x, ok := n.(*ast.CallExpr)
			if !ok {
				return true
			}
			fun := ast.Unparen(x.Fun)
			if tv, has := d.p.Info.Types[fun]; has && (tv.IsType() || tv.IsBuiltin()) {
				return true
			}
			c := callee(d.p.Info, fun)
			switch {
			case c == nil:
				if w.syncRef(d.p, d.f, fun) || w.funcValueCall(d.p, fun, x) {
					w.rel[fn] = true
				}
			case w.isSync(c) || w.stmtMethod(c) || c.Name() == "WithTx" && c.Pkg() != nil && c.Pkg().Path() == w.tw.Mod+modDB:
				w.rel[fn] = true
			default:
				if sel, isSel := fun.(*ast.SelectorExpr); isSel {
					if s := d.p.Info.Selections[sel]; s != nil && types.IsInterface(s.Recv()) {
						impls := w.implementers(s.Recv(), c)
						if len(impls) == 0 && w.touchesTx(d.p, x) {
							w.rel[fn] = true
						}
						edges[fn] = append(edges[fn], impls...)
						return true
					}
				}
				if w.funcs[c.Origin()].fd != nil {
					edges[fn] = append(edges[fn], c.Origin())
				}
			}
			return true
		})
	}
	for changed := true; changed; {
		changed = false
		for fn, es := range edges {
			for _, e := range es {
				if w.rel[e] && !w.rel[fn] {
					w.rel[fn], changed = true, true
				}
			}
		}
	}
}

// funcValueCall: a call of a function value is relevant when it receives the transaction, when something is known to be assigned to
// the value, or when the value is a local or parameter (the caller may bind a closure to it).
func (w *world) funcValueCall(p *typedkit.Pkg, fun ast.Expr, x *ast.CallExpr) bool {
	if w.touchesTx(p, x) {
		return true
	}
	obj := funcVar(p, fun)
	if obj == nil {
		return false
	}
	v, _ := obj.(*types.Var)
	return len(w.targets[obj]) > 0 || v != nil && !v.IsField()
}
