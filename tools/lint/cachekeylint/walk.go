package main

import (
	"go/ast"
	"go/token"
)

func (w *world) walkFunc(fn *fnInfo) {
	if fn.decl.Body != nil {
		w.next[fn.obj] = w.stmts(fn.decl.Body.List, refset{}, fn.k)
	}
}

func (w *world) stmts(list []ast.Stmt, st refset, k kctx) refset {
	for _, s := range list {
		st = w.stmt(s, st, k)
	}
	return st
}

func (w *world) stmt(s ast.Stmt, st refset, k kctx) refset {
	switch x := s.(type) {
	case nil:
		return st
	case *ast.BlockStmt:
		w.stmts(x.List, st, k)
		return st.minus(assignedIn(k, x))
	case *ast.IfStmt:
		return w.ifStmt(x, st, k)
	case *ast.LabeledStmt:
		return w.stmt(x.Stmt, st, k)
	case *ast.AssignStmt:
		return w.assign(x, st, k)
	case *ast.DeclStmt:
		w.decl(x.Decl, st, k)
		return st
	case *ast.IncDecStmt:
		w.markWrite(x.X)
		w.scan(x, st, k)
		return st.minus(assignedIn(k, x))
	case *ast.ForStmt, *ast.RangeStmt, *ast.SwitchStmt, *ast.TypeSwitchStmt, *ast.SelectStmt:
		w.compound(s, st.minus(assignedIn(k, s)), k)
		return st.minus(assignedIn(k, s))
	}
	w.scan(s, st, k)
	return st
}

// compound walks a loop, switch or select with the refusals of variables assigned inside it dropped, since an earlier iteration or
// case may have changed them. Nothing proved inside it dominates the code after it.
func (w *world) compound(s ast.Stmt, st refset, k kctx) {
	switch x := s.(type) {
	case *ast.ForStmt:
		st = w.stmt(x.Init, st, k)
		w.scan(x.Cond, st, k)
		w.stmt(x.Post, st, k)
		w.stmts(x.Body.List, st, k)
	case *ast.RangeStmt:
		w.scan(x.X, st, k)
		w.rangeVars(x, k)
		w.stmts(x.Body.List, st, k)
	case *ast.SwitchStmt:
		st = w.stmt(x.Init, st, k)
		w.scan(x.Tag, st, k)
		w.clauses(x.Body, st, k)
	case *ast.TypeSwitchStmt:
		st = w.stmt(x.Init, st, k)
		w.scan(x.Assign, st, k)
		w.clauses(x.Body, st, k)
	case *ast.SelectStmt:
		w.clauses(x.Body, st, k)
	}
}

func (w *world) clauses(b *ast.BlockStmt, st refset, k kctx) {
	for _, c := range b.List {
		switch x := c.(type) {
		case *ast.CaseClause:
			for _, e := range x.List {
				w.scan(e, st, k)
			}
			w.stmts(x.Body, st, k)
		case *ast.CommClause:
			cs := w.stmt(x.Comm, st, k)
			w.stmts(x.Body, cs, k)
		}
	}
}

func (w *world) rangeVars(x *ast.RangeStmt, k kctx) {
	for i, e := range []ast.Expr{x.Key, x.Value} {
		id, ok := e.(*ast.Ident)
		if !ok || id.Name == "_" {
			continue
		}
		if o := objOf(k, id); o != nil {
			if i == 0 && x.Tok == token.DEFINE {
				w.rkey[o] = asg{x.X, k}
			} else {
				w.bad[o] = true
			}
		}
	}
}

func (w *world) ifStmt(x *ast.IfStmt, st refset, k kctx) refset {
	st = w.stmt(x.Init, st, k)
	w.scan(x.Cond, st, k)
	yes, no := w.refWhen(x.Cond, true, k), w.refWhen(x.Cond, false, k)
	w.stmts(x.Body.List, st.with(yes), k)
	if x.Else != nil {
		w.stmt(x.Else, st.with(no), k)
	}
	out := st.minus(assignedIn(k, x.Body), assignedIn(k, x.Else))
	switch {
	case terminates(x.Body.List, k) && (x.Else == nil || !terminates([]ast.Stmt{x.Else}, k)):
		out = out.with(no)
	case x.Else != nil && terminates([]ast.Stmt{x.Else}, k) && !terminates(x.Body.List, k):
		out = out.with(yes)
	}
	return out
}
