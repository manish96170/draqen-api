package main

import (
	"go/ast"
	"go/token"
	"go/types"

	"github.com/manish96170/draqen-api/tools/lint/typedkit"
)

// emitFn receives every expression a statement writes through. direct is true for the left side of an assignment, where a local
// variable on its own is only rebound.
type emitFn func(target ast.Expr, at ast.Node, vals []ast.Expr, k kctx, direct bool)

var mutatingNames = map[string]bool{"store": true, "set": true, "put": true, "add": true, "delete": true, "remove": true, "swap": true,
	"compareandswap": true, "compareanddelete": true, "loadorstore": true, "loadandstore": true, "loadanddelete": true, "push": true,
	"pop": true, "insert": true, "append": true, "reset": true, "clear": true, "update": true, "write": true, "register": true,
	"setdefault": true, "incr": true, "inc": true, "and": true, "or": true}

var extMutators = map[string]map[string]bool{"sort": nil, "slices": {"Sort": true, "SortFunc": true, "SortStableFunc": true, "Reverse": true,
	"Insert": true, "Delete": true, "Clear": true, "Compact": true, "CompactFunc": true, "Replace": true}, "maps": {"Copy": true, "DeleteFunc": true,
	"Insert": true, "Clear": true}}

// eachWrite walks n and reports every write: assignments, increments, delete, clear, copy, addresses passed on, references passed to
// functions that mutate them, and methods (called or taken as values) that mutate their receiver.
func (w *world) eachWrite(n ast.Node, k kctx, emit emitFn) {
	asFun := map[ast.Node]bool{}
	ast.Inspect(n, func(m ast.Node) bool {
		switch x := m.(type) {
		case *ast.FuncLit:
			lk := k
			lk.lit = true
			w.eachWrite(x.Body, lk, emit)
			return false
		case *ast.AssignStmt:
			if x.Tok != token.DEFINE {
				for i, l := range x.Lhs {
					var vals []ast.Expr
					if len(x.Lhs) == len(x.Rhs) {
						vals = x.Rhs[i : i+1]
					}
					emit(l, x, vals, k, true)
				}
			}
		case *ast.IncDecStmt:
			emit(x.X, x, nil, k, true)
		case *ast.RangeStmt:
			if x.Tok == token.ASSIGN {
				for _, e := range []ast.Expr{x.Key, x.Value} {
					if e != nil {
						emit(e, x, nil, k, true)
					}
				}
			}
		case *ast.CallExpr:
			f := ast.Unparen(x.Fun)
			asFun[f] = true
			w.callWrites(x, k, emit)
		case *ast.SelectorExpr:
			if !asFun[x] {
				if sel := k.p.Info.Selections[x]; sel != nil && sel.Kind() == types.MethodVal && w.mutatesMethod(sel, 0) {
					emit(x.X, x, nil, k, false)
				}
			}
		}
		return true
	})
}

func (w *world) callWrites(x *ast.CallExpr, k kctx, emit emitFn) {
	info := k.p.Info
	if id, ok := ast.Unparen(x.Fun).(*ast.Ident); ok {
		if b, ok := info.Uses[id].(*types.Builtin); ok && len(x.Args) > 0 && (b.Name() == "delete" || b.Name() == "clear" || b.Name() == "copy") {
			emit(x.Args[0], x, x.Args[1:], k, false)
		}
	}
	for _, a := range x.Args {
		if u, ok := ast.Unparen(a).(*ast.UnaryExpr); ok && u.Op == token.AND {
			emit(u.X, x, nil, k, false)
		}
	}
	fn := typedkit.CalleeOf(info, x.Fun)
	if fn == nil {
		return
	}
	if p := fn.Pkg(); p != nil && len(x.Args) > 0 {
		if names, ok := extMutators[p.Path()]; ok && (names == nil || names[fn.Name()]) {
			emit(x.Args[0], x, nil, k, false)
		}
	}
	if s, ok := ast.Unparen(x.Fun).(*ast.SelectorExpr); ok {
		if sel := info.Selections[s]; sel != nil && sel.Kind() == types.MethodVal && w.mutatesMethod(sel, 0) {
			emit(s.X, x, x.Args, k, false)
		}
	}
	if w.funcs[fn.Origin()] != nil {
		for i, a := range x.Args {
			if refType(info.Types[a].Type) && w.mutatesParam(fn.Origin(), i) {
				emit(a, x, nil, k, false)
			}
		}
	}
}
