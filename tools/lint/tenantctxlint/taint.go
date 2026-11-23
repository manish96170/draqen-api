package main

import (
	"go/ast"
	"go/token"
	"go/types"
)

// tainted reports whether the statement at reads a value that came in through a parameter: an argument, a key or a body from the
// caller. A write that depends on no parameter (a counter, a lazily built value) carries no caller data.
func (w *world) tainted(at ast.Node, k kctx) bool {
	if _, isMethodValue := at.(*ast.SelectorExpr); isMethodValue {
		return true
	}
	var set map[types.Object]bool
	if k.fn != nil {
		set = w.taintOf(k.fn)
	} else if k.lit {
		return true
	}
	hit := false
	ast.Inspect(at, func(n ast.Node) bool {
		if id, ok := n.(*ast.Ident); ok && set[k.p.Info.Uses[id]] {
			hit = true
		}
		return !hit
	})
	return hit
}

func (w *world) taintOf(fn *types.Func) map[types.Object]bool {
	if t, ok := w.taint[fn]; ok {
		return t
	}
	set := map[types.Object]bool{}
	w.taint[fn] = set
	fd := w.funcs[fn]
	if fd == nil || fd.decl.Body == nil {
		return set
	}
	info := fd.k.p.Info
	addFields := func(fl *ast.FieldList) {
		if fl == nil {
			return
		}
		for _, f := range fl.List {
			for _, id := range f.Names {
				if o := info.Defs[id]; o != nil && !isContext(o.Type()) {
					set[o] = true
				}
			}
		}
	}
	addFields(fd.decl.Recv)
	addFields(fd.decl.Type.Params)
	ast.Inspect(fd.decl.Body, func(n ast.Node) bool {
		if lit, ok := n.(*ast.FuncLit); ok {
			addFields(lit.Type.Params)
		}
		return true
	})
	for round := 0; round < 3; round++ {
		ast.Inspect(fd.decl.Body, func(n ast.Node) bool {
			switch x := n.(type) {
			case *ast.AssignStmt:
				if x.Tok == token.DEFINE || x.Tok == token.ASSIGN {
					for i, l := range x.Lhs {
						if id, ok := l.(*ast.Ident); ok && hasTaint(rhsOf(x, i), info, set) {
							if o := objOf(fd.k, id); o != nil {
								set[o] = true
							}
						}
					}
				}
			case *ast.RangeStmt:
				if hasTaint(x.X, info, set) {
					for _, e := range []ast.Expr{x.Key, x.Value} {
						if id, ok := e.(*ast.Ident); ok {
							if o := objOf(fd.k, id); o != nil {
								set[o] = true
							}
						}
					}
				}
			}
			return true
		})
	}
	return set
}

func rhsOf(x *ast.AssignStmt, i int) ast.Node {
	if len(x.Lhs) == len(x.Rhs) {
		return x.Rhs[i]
	}
	return x.Rhs[0]
}

func hasTaint(n ast.Node, info *types.Info, set map[types.Object]bool) bool {
	hit := false
	ast.Inspect(n, func(m ast.Node) bool {
		if id, ok := m.(*ast.Ident); ok && set[info.Uses[id]] {
			hit = true
		}
		return !hit
	})
	return hit
}

// isContext reports a context.Context: it carries cancellation, and what it carries is judged where it is stored.
func isContext(t types.Type) bool {
	n, ok := t.(*types.Named)
	return ok && n.Obj().Pkg() != nil && n.Obj().Pkg().Path() == "context" && n.Obj().Name() == "Context"
}
