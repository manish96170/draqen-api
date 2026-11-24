package main

import (
	"go/ast"
	"go/types"

	"github.com/manish96170/draqen-api/tools/lint/typedkit"
)

// callee resolves the declared function a call expression names, also through embedding and generic instantiation.
func callee(info *types.Info, fun ast.Expr) *types.Func {
	if il, ok := ast.Unparen(fun).(*ast.IndexListExpr); ok {
		return callee(info, il.X)
	}
	return typedkit.CalleeOf(info, fun)
}

// recvOf returns the package path and type name of the receiver of a method, or "".
func recvOf(fn *types.Func) (path, name string) {
	sig, _ := fn.Type().(*types.Signature)
	if sig == nil || sig.Recv() == nil {
		return "", ""
	}
	t := sig.Recv().Type()
	if p, ok := t.(*types.Pointer); ok {
		t = p.Elem()
	}
	if n, ok := t.(*types.Named); ok && n.Obj().Pkg() != nil {
		return n.Obj().Pkg().Path(), n.Obj().Name()
	}
	return "", ""
}

// implementers lists, for an interface method, the declared methods of every concrete type of the module that implements the interface.
func (w *world) implementers(iface types.Type, m *types.Func) []*types.Func {
	key := iface.String() + "." + m.FullName()
	if got, ok := w.impls[key]; ok {
		return got
	}
	it, _ := iface.Underlying().(*types.Interface)
	var out []*types.Func
	for _, nt := range w.named {
		if it == nil {
			break
		}
		ptr := types.NewPointer(nt)
		if !types.Implements(ptr, it) {
			continue
		}
		if o, _, _ := types.LookupFieldOrMethod(ptr, true, m.Pkg(), m.Name()); o != nil {
			if fn, ok := o.(*types.Func); ok && w.funcs[fn.Origin()].fd != nil {
				out = append(out, fn.Origin())
			}
		}
	}
	w.impls[key] = out
	return out
}
