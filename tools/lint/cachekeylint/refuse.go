package main

import (
	"go/ast"
	"go/token"
	"go/types"
)

// guardCall returns the tenantcache member a call expression names and the call, or "" and nil.
func guardCall(k kctx, e ast.Expr) (string, *ast.CallExpr) {
	call, ok := ast.Unparen(e).(*ast.CallExpr)
	if !ok {
		return "", nil
	}
	return k.p.CacheMember(k.f, call.Fun), call
}

func isNilIdent(k kctx, e ast.Expr) bool {
	id, ok := ast.Unparen(e).(*ast.Ident)
	if !ok {
		return false
	}
	_, isNil := k.p.Info.Uses[id].(*types.Nil)
	return isNil
}

func (w *world) keyArg(k kctx, call *ast.CallExpr) types.Object {
	if call != nil && len(call.Args) == 1 {
		if id, ok := ast.Unparen(call.Args[0]).(*ast.Ident); ok {
			return objOf(k, id)
		}
	}
	return nil
}

// refWhen returns the key variables that the condition proves refused (true) or error keys (false) when it evaluates to truth.
func (w *world) refWhen(e ast.Expr, truth bool, k kctx) map[types.Object]bool {
	out := map[types.Object]bool{}
	merge := func(m map[types.Object]bool) {
		for o, v := range m {
			out[o] = v
		}
	}
	switch x := ast.Unparen(e).(type) {
	case *ast.CallExpr:
		if name, call := guardCall(k, x); name == "IsErrorKey" {
			if o := w.keyArg(k, call); o != nil {
				out[o] = !truth
			}
		}
	case *ast.UnaryExpr:
		if x.Op == token.NOT {
			merge(w.refWhen(x.X, !truth, k))
		}
	case *ast.BinaryExpr:
		switch {
		case x.Op == token.LAND && truth, x.Op == token.LOR && !truth:
			merge(w.refWhen(x.X, truth, k))
			merge(w.refWhen(x.Y, truth, k))
		case (x.Op == token.NEQ || x.Op == token.EQL) && isNilIdent(k, x.Y):
			if o := w.guardObj(x.X, k); o != nil {
				out[o] = truth == (x.Op == token.EQL)
			}
		}
	}
	return out
}

// guardObj resolves `tenantcache.Guard(k)` or an error variable assigned from it to the key variable it refuses.
func (w *world) guardObj(e ast.Expr, k kctx) types.Object {
	if name, call := guardCall(k, e); name == "Guard" {
		return w.keyArg(k, call)
	}
	if id, ok := ast.Unparen(e).(*ast.Ident); ok {
		return w.errOf[objOf(k, id)]
	}
	return nil
}

func terminates(list []ast.Stmt, k kctx) bool {
	if len(list) == 0 {
		return false
	}
	switch s := list[len(list)-1].(type) {
	case *ast.ReturnStmt:
		return true
	case *ast.BranchStmt:
		return s.Tok != token.FALLTHROUGH
	case *ast.BlockStmt:
		return terminates(s.List, k)
	case *ast.LabeledStmt:
		return terminates([]ast.Stmt{s.Stmt}, k)
	case *ast.IfStmt:
		return s.Else != nil && terminates(s.Body.List, k) && terminates([]ast.Stmt{s.Else}, k)
	case *ast.ExprStmt:
		call, ok := s.X.(*ast.CallExpr)
		if !ok {
			return false
		}
		switch f := ast.Unparen(call.Fun).(type) {
		case *ast.Ident:
			_, builtin := k.p.Info.Uses[f].(*types.Builtin)
			return builtin && f.Name == "panic"
		case *ast.SelectorExpr:
			if id, ok := f.X.(*ast.Ident); ok {
				p := k.p.PkgOf(id)
				return p == "os" && f.Sel.Name == "Exit" || p == "log" && len(f.Sel.Name) >= 5 && f.Sel.Name[:5] == "Fatal"
			}
		}
	}
	return false
}

// assignedIn collects the variables assigned, incremented or address-taken anywhere inside n.
func assignedIn(k kctx, n ast.Node) map[types.Object]bool {
	out := map[types.Object]bool{}
	if n == nil {
		return out
	}
	add := func(e ast.Expr) {
		if id, ok := ast.Unparen(e).(*ast.Ident); ok {
			if o := objOf(k, id); o != nil {
				out[o] = true
			}
		}
	}
	ast.Inspect(n, func(m ast.Node) bool {
		switch x := m.(type) {
		case *ast.AssignStmt:
			for _, l := range x.Lhs {
				add(l)
			}
		case *ast.IncDecStmt:
			add(x.X)
		case *ast.RangeStmt:
			if x.Key != nil {
				add(x.Key)
			}
			if x.Value != nil {
				add(x.Value)
			}
		case *ast.UnaryExpr:
			if x.Op == token.AND {
				add(x.X)
			}
		}
		return true
	})
	return out
}
