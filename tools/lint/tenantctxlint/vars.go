package main

import (
	"go/ast"
	"go/types"
	"sort"
	"strings"
)

// static reports a literal built only of constants, type names and nested literals: a lookup table or a constant.
func static(e ast.Expr, info *types.Info) bool {
	if tv, ok := info.Types[e]; ok && tv.Value != nil {
		return true
	}
	switch x := ast.Unparen(e).(type) {
	case *ast.CompositeLit:
		for _, el := range x.Elts {
			if !static(el, info) {
				return false
			}
		}
		return true
	case *ast.KeyValueExpr:
		return static(x.Key, info) && static(x.Value, info)
	case *ast.UnaryExpr:
		return static(x.X, info)
	case *ast.Ident:
		switch info.Uses[x].(type) {
		case *types.Const, *types.Nil, *types.TypeName:
			return true
		}
	case *ast.ArrayType, *ast.MapType:
		return true
	}
	return false
}

// embedded reports a variable filled by the compiler from a //go:embed file: it is a constant in effect.
func embedded(v *pvar) bool {
	for _, d := range []*ast.CommentGroup{v.spec.Doc, v.gen.Doc} {
		if d == nil {
			continue
		}
		for _, c := range d.List {
			if strings.HasPrefix(c.Text, "//go:embed") {
				return true
			}
		}
	}
	return false
}

func (w *world) varFindings() {
	vs := make([]*pvar, 0, len(w.vars))
	for _, v := range w.vars {
		vs = append(vs, v)
	}
	sort.Slice(vs, func(i, j int) bool { return vs[i].pos < vs[j].pos })
	for _, v := range vs {
		if !v.capable || immutable(v.obj.Type()) || embedded(v) && !v.written {
			continue
		}
		if len(v.spec.Values) == len(v.spec.Names) && static(v.spec.Values[v.idx], v.k.p.Info) && !v.written {
			continue
		}
		w.add(v.pos, "pkg-var-tenant", "package-level variable "+v.obj.Name()+": its type or name can hold request or tenant data; keep tenant data in RequestContext or a tenantcache")
	}
}
