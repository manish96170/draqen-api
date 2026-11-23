package main

import (
	"go/ast"
	"go/token"
)

// guardArg returns the identifier passed to tenantcache.Guard in e, or nil.
func (c *ctx) guardArg(e ast.Expr) *ast.Ident {
	if name, call := c.tcCall(e); name == "Guard" && len(call.Args) == 1 {
		id, _ := ast.Unparen(call.Args[0]).(*ast.Ident)
		return id
	}
	return nil
}

func isNil(e ast.Expr) bool { id, ok := ast.Unparen(e).(*ast.Ident); return ok && id.Name == "nil" }

func exits(b *ast.BlockStmt) bool {
	if b == nil || len(b.List) == 0 {
		return false
	}
	switch s := b.List[len(b.List)-1].(type) {
	case *ast.ReturnStmt:
		return true
	case *ast.ExprStmt:
		call, ok := s.X.(*ast.CallExpr)
		id, _ := call.Fun.(*ast.Ident)
		return ok && id != nil && id.Name == "panic"
	}
	return false
}

// findGuards records the parameters that are refused when tenantcache.Guard fails and the function then returns:
// `if err := Guard(k); err != nil { return }`, `if Guard(k) != nil { return }` and `err := Guard(k)` followed by that if.
func (c *ctx) findGuards(root ast.Node) {
	errOf := map[*ast.Object]*ast.Ident{}
	ast.Inspect(root, func(n ast.Node) bool {
		if as, ok := n.(*ast.AssignStmt); ok && len(as.Lhs) == 1 && len(as.Rhs) == 1 {
			if id, ok := as.Lhs[0].(*ast.Ident); ok && id.Obj != nil {
				if g := c.guardArg(as.Rhs[0]); g != nil {
					errOf[id.Obj] = g
				}
			}
		}
		is, ok := n.(*ast.IfStmt)
		if !ok {
			return true
		}
		if is.Init != nil {
			ast.Inspect(is.Init, func(m ast.Node) bool {
				if as, ok := m.(*ast.AssignStmt); ok && len(as.Lhs) == 1 && len(as.Rhs) == 1 {
					if id, ok := as.Lhs[0].(*ast.Ident); ok && id.Obj != nil {
						if g := c.guardArg(as.Rhs[0]); g != nil {
							errOf[id.Obj] = g
						}
					}
				}
				return true
			})
		}
		b, ok := is.Cond.(*ast.BinaryExpr)
		if !ok || b.Op != token.NEQ || !isNil(b.Y) || !exits(is.Body) {
			return true
		}
		g := c.guardArg(b.X)
		if id, ok := b.X.(*ast.Ident); ok && id.Obj != nil {
			g = errOf[id.Obj]
		}
		if g != nil && g.Obj != nil {
			c.guarded[g.Obj] = is.End()
		}
		return true
	})
}

// errBranches returns the source ranges where an IsErrorKey or non-nil Guard check holds, i.e. the key is an error key.
func (c *ctx) errBranches(root ast.Node) [][2]token.Pos {
	var out [][2]token.Pos
	ast.Inspect(root, func(n ast.Node) bool {
		is, ok := n.(*ast.IfStmt)
		if !ok {
			return true
		}
		inBody, inElse := c.polarity(is.Cond)
		if inBody {
			out = append(out, [2]token.Pos{is.Body.Pos(), is.Body.End()})
		}
		if inElse && is.Else != nil {
			out = append(out, [2]token.Pos{is.Else.Pos(), is.Else.End()})
		}
		return true
	})
	return out
}

// polarity reports whether the true branch (body) and the false branch (else) of cond see an error key.
func (c *ctx) polarity(e ast.Expr) (body, els bool) {
	switch x := ast.Unparen(e).(type) {
	case *ast.CallExpr:
		name, _ := c.tcCall(x)
		return name == "IsErrorKey", false
	case *ast.UnaryExpr:
		if x.Op == token.NOT {
			b, el := c.polarity(x.X)
			return el, b
		}
	case *ast.BinaryExpr:
		a1, a2 := c.polarity(x.X)
		b1, b2 := c.polarity(x.Y)
		switch x.Op {
		case token.LAND:
			return a1 || b1, false
		case token.LOR:
			return false, a2 || b2
		case token.NEQ:
			if name, _ := c.tcCall(x.X); name == "Guard" && isNil(x.Y) {
				return true, false
			}
		}
	}
	return false, false
}
