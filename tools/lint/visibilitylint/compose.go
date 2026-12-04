package main

import (
	"go/ast"
	"go/token"
	"go/types"
	"sort"
)

type event struct {
	pos   token.Pos
	write bool
}

// composes reports whether fn assigns the result of Compose(ctx, q, req) to a resolved variable whose next use
// is a read. Bindings compare by object identity, so a shadowing name never counts; an unresolved name, a blank
// result, a write before the first read and a read that only feeds `_ =` all fail closed. Flow is source order
// (branches and loops are not modelled), and the receiver of Compose is matched by name only: resolving it needs
// the whole package (proposal awaiting owner).
func composes(fn *ast.FuncDecl, info *types.Info) bool {
	events := map[types.Object][]event{}
	skip := map[*ast.Ident]bool{}
	add := func(id *ast.Ident, write bool, pos token.Pos) {
		if o := objOf(info, id); o != nil && !skip[id] {
			events[o] = append(events[o], event{pos, write})
		}
	}
	ast.Inspect(fn.Body, func(n ast.Node) bool {
		as, ok := n.(*ast.AssignStmt)
		if !ok || (as.Tok != token.ASSIGN && as.Tok != token.DEFINE) {
			return true
		}
		blank := true
		for _, l := range as.Lhs {
			if id, ok := l.(*ast.Ident); !ok || id.Name != "_" {
				blank = false
			}
		}
		for _, r := range as.Rhs {
			if id, ok := r.(*ast.Ident); ok && blank {
				skip[id] = true
			}
		}
		for _, l := range as.Lhs {
			if id, ok := l.(*ast.Ident); ok {
				add(id, true, as.End())
				skip[id] = true
			}
		}
		return true
	})
	ast.Inspect(fn.Body, func(n ast.Node) bool {
		if id, ok := n.(*ast.Ident); ok {
			add(id, false, id.Pos())
		}
		return true
	})
	found := false
	ast.Inspect(fn.Body, func(n ast.Node) bool {
		as, ok := n.(*ast.AssignStmt)
		if !ok || len(as.Rhs) != 1 || len(as.Lhs) == 0 {
			return true
		}
		c, ok := as.Rhs[0].(*ast.CallExpr)
		if !ok || len(c.Args) != 3 {
			return true
		}
		sel, ok := c.Fun.(*ast.SelectorExpr)
		id, isID := as.Lhs[0].(*ast.Ident)
		if !ok || sel.Sel.Name != "Compose" || !isID || id.Name == "_" {
			return true
		}
		if o := objOf(info, id); o != nil && readNext(events[o], as.End()) {
			found = true
		}
		return true
	})
	return found
}

// readNext reports whether the first event at or after pos is a read; an equal position is a write of the same statement.
func readNext(ev []event, pos token.Pos) bool {
	sort.SliceStable(ev, func(i, j int) bool { return ev[i].pos < ev[j].pos })
	for _, e := range ev {
		if e.pos > pos {
			return !e.write
		}
	}
	return false
}
