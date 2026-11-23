package main

import (
	"go/ast"
	"go/token"
	"go/types"
	"strings"
)

var tierCompare = map[string]bool{"EqualFold": true, "Equal": true, "Compare": true, "Contains": true, "HasPrefix": true, "HasSuffix": true, "Index": true}

// isTier reports a deployment tier: a value of tenancy.Tier, the Tier field of a Placement, or a variable assigned from either. A
// field named Tier on another type (an admin role tier, ADR-013 2.6) is not one.
func (w *world) isTier(e ast.Expr, k kctx) bool {
	if t := k.p.Info.Types[e].Type; t != nil {
		if n, ok := t.(*types.Named); ok && n.Obj().Pkg() != nil && n.Obj().Pkg().Path() == w.mod+"/internal/platform/tenancy" && n.Obj().Name() == "Tier" {
			return true
		}
	}
	switch x := ast.Unparen(e).(type) {
	case *ast.Ident:
		return w.tier[objOf(k, x)]
	case *ast.SelectorExpr:
		if s := k.p.Info.Selections[x]; s != nil && s.Kind() == types.FieldVal && x.Sel.Name == "Tier" {
			t := s.Recv()
			if p, ok := t.(*types.Pointer); ok {
				t = p.Elem()
			}
			n, ok := t.(*types.Named)
			return ok && n.Obj().Name() == "Placement"
		}
	case *ast.CallExpr:
		return len(x.Args) == 1 && w.isTierConv(x, k) && w.isTier(x.Args[0], k)
	}
	return false
}

func (w *world) isTierConv(x *ast.CallExpr, k kctx) bool {
	tv, ok := k.p.Info.Types[x.Fun]
	return ok && tv.IsType()
}

func (w *world) tierAliases() {
	for round := 0; round < 3; round++ {
		for _, p := range w.tw.Pkgs {
			for _, f := range p.Files {
				k := kctx{p: p, f: f}
				ast.Inspect(f, func(n ast.Node) bool {
					if as, ok := n.(*ast.AssignStmt); ok && len(as.Lhs) == len(as.Rhs) {
						for i, l := range as.Lhs {
							if id, ok := l.(*ast.Ident); ok && w.isTier(as.Rhs[i], k) {
								if o := objOf(k, id); o != nil {
									w.tier[o] = true
								}
							}
						}
					}
					return true
				})
			}
		}
	}
}

// tierFindings flags branching on a deployment tier outside internal/platform/db (F00 16.1 rule 3).
func (w *world) tierFindings() {
	for _, p := range w.tw.Pkgs {
		if strings.HasPrefix(p.Rels[0], "internal/platform/db/") {
			continue
		}
		for _, f := range p.Files {
			k := kctx{p: p, f: f}
			ast.Inspect(f, func(n ast.Node) bool {
				hit := false
				switch x := n.(type) {
				case *ast.BinaryExpr:
					hit = (x.Op == token.EQL || x.Op == token.NEQ) && (w.isTier(x.X, k) || w.isTier(x.Y, k))
				case *ast.CallExpr:
					if s, ok := x.Fun.(*ast.SelectorExpr); ok && tierCompare[s.Sel.Name] {
						for _, a := range x.Args {
							hit = hit || w.isTier(a, k)
						}
					}
				case *ast.SwitchStmt:
					hit = x.Tag != nil && w.isTier(x.Tag, k)
				}
				if hit {
					w.add(n.Pos(), "tier-branch", "branching on a deployment tier outside internal/platform/db; tiers differ only in DSN, search_path and role")
				}
				return true
			})
		}
	}
}
