package main

import "go/ast"

func (k *walker) assignStmt(fr *frame, s *st, x *ast.AssignStmt) {
	for i, r := range x.Rhs {
		if i < len(x.Lhs) && k.skipValue(fr, x.Lhs[i], r) {
			continue
		}
		k.expr(fr, s, r)
	}
	for _, l := range x.Lhs {
		if _, ok := ast.Unparen(l).(*ast.Ident); !ok {
			k.expr(fr, s, l)
		}
	}
}

func (k *walker) genDecl(fr *frame, s *st, gd *ast.GenDecl) {
	for _, sp := range gd.Specs {
		if vs, ok := sp.(*ast.ValueSpec); ok {
			for i, v := range vs.Values {
				if i < len(vs.Names) && k.skipValue(fr, vs.Names[i], v) {
					continue
				}
				k.expr(fr, s, v)
			}
		}
	}
}

// skipValue: a function value stored in a variable or field is walked where it is called, and `_ = f` is not a use.
func (k *walker) skipValue(fr *frame, lhs, rhs ast.Expr) bool {
	if id, ok := ast.Unparen(lhs).(*ast.Ident); ok && id.Name == "_" {
		if _, isID := ast.Unparen(rhs).(*ast.Ident); isID {
			return true
		}
	}
	if _, isLit := ast.Unparen(rhs).(*ast.FuncLit); isLit {
		return funcVar(fr.p, lhs) != nil
	}
	return false
}
