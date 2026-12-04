package main

import (
	"go/ast"
	"go/types"
	"strings"
)

// mutatesMethod decides whether a method changes the value it is called on: a module method by its body, an interface or external
// method by the sync, atomic and verb vocabulary.
func (w *world) mutatesMethod(sel *types.Selection, depth int) bool {
	fn, ok := sel.Obj().(*types.Func)
	if !ok || depth > 4 {
		return depth > 4
	}
	fn = fn.Origin()
	if fd := w.funcs[fn]; fd != nil && fd.decl.Body != nil && !types.IsInterface(sel.Recv()) {
		return w.mutatesRecv(fn, fd, depth)
	}
	name := strings.ToLower(fn.Name())
	if p := fn.Pkg(); p != nil {
		switch p.Path() {
		case "sync":
			return syncMutates(sel.Recv(), name)
		case "sync/atomic":
			return name != "load"
		}
	}
	return mutatingNames[name]
}

// syncMutates covers the sync types that hold data: Map and Pool. Mutexes, wait groups and once values hold no tenant data.
func syncMutates(recv types.Type, name string) bool {
	if p, ok := recv.(*types.Pointer); ok {
		recv = p.Elem()
	}
	n, ok := recv.(*types.Named)
	if !ok {
		return false
	}
	switch n.Obj().Name() {
	case "Map":
		return name != "load" && name != "range"
	case "Pool":
		return name == "put"
	}
	return false
}

func (w *world) mutatesRecv(fn *types.Func, fd *fnDecl, depth int) bool {
	key := fn.FullName() + "#r"
	if v, seen := w.mut[key]; seen {
		return v
	}
	w.mut[key] = false
	if fd.decl.Recv == nil || len(fd.decl.Recv.List) == 0 || len(fd.decl.Recv.List[0].Names) == 0 {
		return false
	}
	recv, _ := fd.k.p.Info.Defs[fd.decl.Recv.List[0].Names[0]].(*types.Var)
	_, isPtr := recv.Type().(*types.Pointer)
	r := w.writesThrough(fd, recv, isPtr)
	w.mut[key] = r
	return r
}

func (w *world) mutatesParam(fn *types.Func, idx int) bool {
	key := fn.FullName() + "#p"
	fd := w.funcs[fn]
	sig := fn.Type().(*types.Signature)
	if fd == nil || fd.decl.Body == nil || idx >= sig.Params().Len() || sig.Variadic() && idx >= sig.Params().Len()-1 {
		return false
	}
	pk := key + string(rune('0'+idx)) //nolint:gosec // G115: value range is bounded by construction (masked, clamped or hashed)
	if v, seen := w.mut[pk]; seen {
		return v
	}
	w.mut[pk] = false
	r := w.writesThrough(fd, sig.Params().At(idx), true)
	w.mut[pk] = r
	return r
}

// writesThrough reports whether fd writes through variable v (a receiver or a reference parameter). A value receiver only counts when
// the write goes through an element or a pointer, since a copy of a struct is changed otherwise.
func (w *world) writesThrough(fd *fnDecl, v *types.Var, anyField bool) bool {
	hit := false
	w.eachWrite(fd.decl.Body, fd.k, func(t ast.Expr, _ ast.Node, _ []ast.Expr, k kctx, direct bool) {
		id, viaRef := chain(t, k)
		if id == nil || k.p.Info.Uses[id] != v && k.p.Info.Defs[id] != v {
			return
		}
		if direct && t == ast.Expr(id) {
			return
		}
		hit = hit || anyField || viaRef
	})
	return hit
}

// chain peels selectors, elements and pointers off an expression and returns its root identifier and whether an element or a pointer
// was crossed.
func chain(e ast.Expr, k kctx) (*ast.Ident, bool) {
	via := false
	for {
		switch x := ast.Unparen(e).(type) {
		case *ast.Ident:
			return x, via
		case *ast.IndexExpr:
			via, e = true, x.X
		case *ast.StarExpr:
			via, e = true, x.X
		case *ast.SliceExpr:
			via, e = true, x.X
		case *ast.UnaryExpr:
			e = x.X
		case *ast.SelectorExpr:
			if t := k.p.Info.Types[x.X].Type; t != nil {
				if _, ok := t.Underlying().(*types.Pointer); ok {
					via = true
				}
			}
			e = x.X
		default:
			return nil, false
		}
	}
}
