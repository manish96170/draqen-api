package main

import (
	"go/ast"
	"go/types"
)

type walker struct {
	w       *world
	report  bool
	depth   int
	stack   map[any]bool
	touched int
	steps   int
	memo    map[memoKey]*st
	un      []unan
	sum     map[any]*st
	hitLog  []any    // the functions whose recursion was cut, in order
	rec     []*frame // active frames with a deferred recover()
}

type budgetError struct{}

func (k *walker) step() {
	if k.steps++; k.steps > maxBudget {
		panic(budgetError{})
	}
}

func (k *walker) block(fr *frame, s *st, list []ast.Stmt) {
	for _, c := range list {
		if s.dead {
			return
		}
		k.stmt(fr, s, c)
	}
}

// branches runs each alternative from the entry state and joins the ones that fall through; an exhaustive set has no fall-through of its own.
func (k *walker) branches(s *st, exhaustive bool, alts ...func(*st)) {
	var out *st
	if !exhaustive {
		out = s.clone()
	}
	for _, a := range alts {
		c := s.clone()
		a(c)
		if out == nil {
			out = c
		} else {
			out.join(c)
		}
	}
	*s = *out
}

func (k *walker) loop(fr *frame, s *st, cond ast.Expr, body *ast.BlockStmt, post ast.Stmt) {
	entry := s.clone()
	for i := 0; i < 2 && !s.dead; i++ {
		k.expr(fr, s, cond)
		k.stmt(fr, s, body)
		if !s.dead {
			k.stmt(fr, s, post)
		}
	}
	s.join(entry)
}

func (k *walker) stmt(fr *frame, s *st, n ast.Stmt) {
	k.step()
	switch x := n.(type) {
	case nil:
	case *ast.BlockStmt:
		if x != nil {
			k.block(fr, s, x.List)
		}
	case *ast.LabeledStmt:
		k.stmt(fr, s, x.Stmt)
	case *ast.ReturnStmt:
		for _, r := range x.Results {
			k.expr(fr, s, r)
		}
		k.exit(fr, s, true)
	case *ast.ExprStmt:
		k.expr(fr, s, x.X)
		k.panics(fr, s, x.X)
	case *ast.IfStmt:
		k.stmt(fr, s, x.Init)
		k.expr(fr, s, x.Cond)
		k.branches(s, false, func(c *st) { k.stmt(fr, c, x.Body) }, func(c *st) { k.stmt(fr, c, x.Else) })
	case *ast.ForStmt:
		k.stmt(fr, s, x.Init)
		k.loop(fr, s, x.Cond, x.Body, x.Post)
	case *ast.RangeStmt:
		k.expr(fr, s, x.X)
		k.loop(fr, s, nil, x.Body, nil)
	case *ast.SwitchStmt:
		k.stmt(fr, s, x.Init)
		k.expr(fr, s, x.Tag)
		k.clauses(fr, s, x.Body)
	case *ast.TypeSwitchStmt:
		k.stmt(fr, s, x.Init)
		k.stmt(fr, s, x.Assign)
		k.clauses(fr, s, x.Body)
	case *ast.SelectStmt:
		k.clauses(fr, s, x.Body)
	case *ast.GoStmt:
		k.goStmt(fr, s, x.Call)
	case *ast.DeferStmt:
		k.evalArgs(fr, s, x.Call)
		s.addDefer(dfr{x.Call, fr})
		if !fr.recovers && k.deferRecovers(fr, x.Call) {
			fr.recovers = true
			k.rec = append(k.rec, fr)
		}
	case *ast.AssignStmt:
		k.assignStmt(fr, s, x)
	case *ast.DeclStmt:
		if gd, ok := x.Decl.(*ast.GenDecl); ok {
			k.genDecl(fr, s, gd)
		}
	default:
		k.children(fr, s, n)
	}
}

func (k *walker) clauses(fr *frame, s *st, body *ast.BlockStmt) {
	var alts []func(*st)
	exhaustive := false
	for _, c := range body.List {
		switch cc := c.(type) {
		case *ast.CaseClause:
			exhaustive = exhaustive || cc.List == nil
			for _, e := range cc.List {
				k.expr(fr, s, e)
			}
			alts = append(alts, func(c *st) { k.block(fr, c, cc.Body) })
		case *ast.CommClause:
			exhaustive = true
			alts = append(alts, func(c *st) { k.stmt(fr, c, cc.Comm); k.block(fr, c, cc.Body) })
		}
	}
	if len(alts) == 0 {
		return
	}
	k.branches(s, exhaustive, alts...)
}

// panics ends the path when the expression statement is a call of the builtin panic.
func (k *walker) panics(fr *frame, s *st, e ast.Expr) {
	if c, ok := ast.Unparen(e).(*ast.CallExpr); ok {
		if id, ok := ast.Unparen(c.Fun).(*ast.Ident); ok && id.Name == "panic" {
			if _, bi := fr.p.Info.Uses[id].(*types.Builtin); bi {
				k.exit(fr, s, false)
			}
		}
	}
}
