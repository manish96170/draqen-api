package main

import (
	"go/ast"
	"go/token"
	"strings"
)

func hasCache(s string) bool { return strings.Contains(strings.ToLower(s), "cache") }

// typeName is the name of the type an expression declares or constructs: *T, T[K], pkg.T, T{}, &T{}, newT().
func typeName(e ast.Expr) string {
	switch x := e.(type) {
	case *ast.StarExpr:
		return typeName(x.X)
	case *ast.UnaryExpr:
		return typeName(x.X)
	case *ast.IndexExpr:
		return typeName(x.X)
	case *ast.IndexListExpr:
		return typeName(x.X)
	case *ast.ParenExpr:
		return typeName(x.X)
	case *ast.Ident:
		return x.Name
	case *ast.SelectorExpr:
		return x.Sel.Name
	case *ast.CompositeLit:
		if x.Type != nil {
			return typeName(x.Type)
		}
	case *ast.CallExpr:
		return typeName(x.Fun)
	}
	return ""
}

func recvName(fd *ast.FuncDecl) string {
	if fd.Recv == nil || len(fd.Recv.List) == 0 {
		return ""
	}
	return typeName(fd.Recv.List[0].Type)
}

func newCtx(u *unit, p *pkgInfo, fd *ast.FuncDecl, root ast.Node) *ctx {
	c := &ctx{u: u, p: p, fd: fd, assigns: map[*ast.Object][]ast.Expr{}, bad: map[*ast.Object]string{},
		rangeOK: map[*ast.Object]bool{}, guarded: map[*ast.Object]token.Pos{}, methodAlias: map[*ast.Object]ast.Expr{}}
	ast.Inspect(root, func(n ast.Node) bool {
		switch x := n.(type) {
		case *ast.AssignStmt:
			c.assign(x)
		case *ast.ValueSpec:
			for i, id := range x.Names {
				switch {
				case id.Obj == nil:
				case len(x.Values) == len(x.Names):
					c.assigns[id.Obj] = append(c.assigns[id.Obj], x.Values[i])
				default:
					c.bad[id.Obj] = "declared without a tenantcache key"
				}
			}
		case *ast.RangeStmt:
			for _, e := range []ast.Expr{x.Key, x.Value} {
				if id, ok := e.(*ast.Ident); ok && id.Obj != nil {
					if c.cacheish(x.X) {
						c.rangeOK[id.Obj] = true
					} else {
						c.bad[id.Obj] = "a range variable"
					}
				}
			}
		case *ast.UnaryExpr:
			if id, ok := x.X.(*ast.Ident); ok && x.Op == token.AND && id.Obj != nil {
				c.bad[id.Obj] = "address-taken"
			}
		}
		return true
	})
	c.findGuards(root)
	return c
}

func (c *ctx) assign(x *ast.AssignStmt) {
	for i, l := range x.Lhs {
		id, ok := l.(*ast.Ident)
		if !ok || id.Obj == nil {
			continue
		}
		if sel, ok := rhsAt(x, i).(*ast.SelectorExpr); ok && c.cacheish(sel.X) && keyed[strings.ToLower(sel.Sel.Name)] {
			c.methodAlias[id.Obj] = sel
		}
		switch {
		case x.Tok != token.ASSIGN && x.Tok != token.DEFINE:
			c.bad[id.Obj] = "modified in place"
		case len(x.Lhs) == len(x.Rhs):
			c.assigns[id.Obj] = append(c.assigns[id.Obj], x.Rhs[i])
		default:
			c.bad[id.Obj] = "assigned from a multi-value expression"
		}
	}
}

func rhsAt(x *ast.AssignStmt, i int) ast.Expr {
	if len(x.Lhs) == len(x.Rhs) {
		return x.Rhs[i]
	}
	return nil
}
