package main

import "go/ast"

func identOf(e ast.Expr) *ast.Ident {
	id, _ := ast.Unparen(e).(*ast.Ident)
	if id == nil {
		return &ast.Ident{}
	}
	return id
}

func (k *walker) loop(cond ast.Expr, body *ast.BlockStmt, post ast.Stmt) {
	entry := k.synced
	for i := 0; i < 2; i++ {
		k.node(cond)
		k.stmt(body)
		k.stmt(post)
	}
	k.synced = k.synced || entry
}

// branches walks each alternative from the same entry state; the state after is the union of the alternatives that fall through.
func (k *walker) branches(alts []ast.Stmt, exhaustive bool) bool {
	entry, out, live := k.synced, false, !exhaustive
	if live {
		out = entry
	}
	for _, a := range alts {
		if a == nil || isNilStmt(a) {
			continue
		}
		k.synced = entry
		if !k.stmt(a) {
			out, live = out || k.synced, true
		}
	}
	k.synced = out
	return !live
}

func isNilStmt(s ast.Stmt) bool { b, ok := s.(*ast.BlockStmt); return ok && b == nil }

func (k *walker) clauses(body *ast.BlockStmt) bool {
	var alts []ast.Stmt
	exhaustive := false
	for _, c := range body.List {
		switch cc := c.(type) {
		case *ast.CaseClause:
			exhaustive = exhaustive || cc.List == nil
			alts = append(alts, &ast.BlockStmt{List: cc.Body})
		case *ast.CommClause:
			exhaustive = true
			alts = append(alts, &ast.BlockStmt{List: append([]ast.Stmt{cc.Comm}, cc.Body...)})
		}
	}
	return k.branches(alts, exhaustive && len(alts) > 0)
}
