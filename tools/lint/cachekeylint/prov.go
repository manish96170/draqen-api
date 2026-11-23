package main

import (
	"go/ast"
	"go/types"
)

// prov reports whether e is built by tenantcache.Key or MustKey on every path (the origin only; refusal is checked separately).
func (w *world) prov(e ast.Expr, k kctx, seen map[types.Object]bool) bool {
	e = ast.Unparen(e)
	if tv := k.p.Info.Types[e]; tv.Value != nil {
		return false
	}
	switch x := e.(type) {
	case *ast.CallExpr:
		if tv, ok := k.p.Info.Types[x.Fun]; ok && tv.IsType() && len(x.Args) == 1 {
			return w.prov(x.Args[0], k, seen)
		}
		switch k.p.CacheMember(k.f, x.Fun) {
		case "MustKey":
			return true
		case "Key":
			return len(x.Args) == 0 || !isNilWS(k, x.Args[0])
		}
		fn, _ := callee(k.p.Info, x.Fun)
		return fn != nil && w.retProv(fn.Origin(), map[*types.Func]bool{})
	case *ast.Ident:
		return w.provVar(objOf(k, x), seen)
	}
	return false
}

func (w *world) provVar(o types.Object, seen map[types.Object]bool) bool {
	if o == nil || seen[o] || w.bad[o] {
		return false
	}
	seen[o] = true
	defer delete(seen, o)
	if r, ok := w.rkey[o]; ok {
		return w.rootVar(r.e, r.k, 0) != nil
	}
	if pr, ok := w.params[o]; ok {
		if !w.callersKnown(pr.fn) {
			return false
		}
		for _, s := range w.sites[pr.fn] {
			if pr.idx >= len(s.call.Args) || s.call.Ellipsis.IsValid() || !w.prov(s.call.Args[pr.idx], s.k, seen) {
				return false
			}
		}
		return true
	}
	if len(w.assigns[o]) == 0 {
		return false
	}
	for _, a := range w.assigns[o] {
		if !w.prov(a.e, a.k, seen) {
			return false
		}
	}
	return true
}

// retProv reports whether every return of fn yields a tenantcache key.
func (w *world) retProv(fn *types.Func, seen map[*types.Func]bool) bool {
	fi := w.funcs[fn]
	if fi == nil || fi.decl.Body == nil || seen[fn] || fi.decl.Type.Results == nil || fi.decl.Type.Results.NumFields() != 1 {
		return false
	}
	if len(fi.decl.Type.Results.List[0].Names) > 0 {
		return false
	}
	seen[fn] = true
	defer delete(seen, fn)
	ok, any := true, false
	ast.Inspect(fi.decl.Body, func(n ast.Node) bool {
		switch x := n.(type) {
		case *ast.FuncLit:
			return false
		case *ast.ReturnStmt:
			any = true
			if len(x.Results) != 1 || !w.prov(x.Results[0], fi.k, map[types.Object]bool{}) {
				ok = false
			}
		}
		return true
	})
	return ok && any
}
