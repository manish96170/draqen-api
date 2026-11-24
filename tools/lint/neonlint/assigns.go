package main

import (
	"go/ast"
	"go/constant"
	gotoken "go/token"
	"go/types"

	"github.com/manish96170/draqen-api/tools/lint/typedkit"
)

// origin follows a local variable that is assigned exactly once to its single right-hand side.
func (r *run) origin(p *typedkit.Pkg, e ast.Expr, depth int) ast.Expr {
	id, ok := e.(*ast.Ident)
	if !ok || depth > 3 || p.Info.Uses[id] == nil {
		return e
	}
	if rhs := r.single[p.Info.Uses[id]]; rhs != nil {
		return r.origin(p, rhs, depth+1)
	}
	return e
}

func (r *run) indexAssigns(p *typedkit.Pkg, f *ast.File) {
	count := map[types.Object]int{}
	def := map[types.Object]ast.Expr{}
	note := func(lhs []ast.Expr, rhs []ast.Expr) {
		for i, l := range lhs {
			id, ok := l.(*ast.Ident)
			if !ok || id.Name == "_" {
				continue
			}
			obj := p.Info.Defs[id]
			if obj == nil {
				obj = p.Info.Uses[id]
			}
			count[obj]++
			if len(rhs) == len(lhs) {
				def[obj] = rhs[i]
			} else if len(rhs) == 1 && i == 0 {
				def[obj] = rhs[0]
			}
		}
	}
	ast.Inspect(f, func(n ast.Node) bool {
		switch x := n.(type) {
		case *ast.AssignStmt:
			note(x.Lhs, x.Rhs)
		case *ast.ValueSpec:
			ids := make([]ast.Expr, len(x.Names))
			for i, nm := range x.Names {
				ids[i] = nm
			}
			note(ids, x.Values)
		case *ast.UnaryExpr:
			if x.Op == gotoken.AND {
				if id, ok := x.X.(*ast.Ident); ok {
					count[p.Info.Uses[id]] += 2
				}
			}
		}
		return true
	})
	for obj, n := range count {
		if n == 1 && def[obj] != nil {
			r.single[obj] = def[obj]
		}
	}
}

func isConstString(p *typedkit.Pkg, e ast.Expr) (string, bool) {
	if tv, ok := p.Info.Types[e]; ok && tv.Value != nil && tv.Value.Kind() == constant.String {
		return constant.StringVal(tv.Value), true
	}
	return "", false
}
