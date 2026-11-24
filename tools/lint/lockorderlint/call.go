package main

import (
	"go/ast"
	"go/types"
)

// call resolves one call and applies its effect to s. eval is false for a deferred or goroutine call whose operands were evaluated already.
func (k *walker) call(fr *frame, s *st, x *ast.CallExpr, eval bool) {
	k.step()
	fun := ast.Unparen(x.Fun)
	info := fr.p.Info
	var bs []bind
	if eval {
		bs = k.evalArgs(fr, s, x)
	} else {
		bs = k.bindsOf(fr, x)
	}
	if tv, has := info.Types[fun]; has && (tv.IsType() || tv.IsBuiltin()) {
		return
	}
	if lit, ok := fun.(*ast.FuncLit); ok {
		k.invoke(fr, s, target{lit: lit, in: fr.fn, p: fr.p, f: fr.f}, bs)
		return
	}
	fn := callee(info, fun)
	switch {
	case fn != nil && k.w.isSync(fn), fn == nil && k.w.syncRef(fr.p, fr.f, fun):
		k.allocation(fr, s, x)
	case fn != nil && fn.Name() == "SendBatch" && k.w.stmtRecv(fn):
	case fn != nil && k.w.stmtMethod(fn):
		k.statement(fr, s, x, fn)
	case fn != nil && fn.Name() == "WithTx" && fn.Pkg() != nil && fn.Pkg().Path() == k.w.tw.Mod+modDB:
		before, rep := k.touched, k.report
		k.report = true
		for _, b := range bs {
			k.runAll(fr, &st{}, b.ts, nil)
		}
		k.touched, k.report = before, rep
	case fn != nil && k.isIfaceCall(fr, fun):
		k.dispatch(fr, s, x, fun, fn, bs)
	case fn != nil && k.w.funcs[fn.Origin()].fd != nil:
		if k.w.rel[fn.Origin()] {
			k.invoke(fr, s, target{fn: fn.Origin()}, bs)
		}
	case fn != nil:
		for _, b := range bs {
			k.runAll(fr, s, b.ts, nil)
		}
	default:
		k.funcValue(fr, s, x, fun, bs)
	}
}

func (k *walker) isIfaceCall(fr *frame, fun ast.Expr) bool {
	sel, ok := fun.(*ast.SelectorExpr)
	if !ok {
		return false
	}
	s := fr.p.Info.Selections[sel]
	return s != nil && types.IsInterface(s.Recv())
}

// dispatch follows an interface method to the declared methods of every module type that implements the interface.
func (k *walker) dispatch(fr *frame, s *st, x *ast.CallExpr, fun ast.Expr, fn *types.Func, bs []bind) {
	recv := fr.p.Info.Selections[fun.(*ast.SelectorExpr)].Recv()
	impls := k.w.implementers(recv, fn)
	if len(impls) == 0 {
		k.unresolved(fr, s, x, fun, fn.Type(), bs)
		return
	}
	var ts []target
	for _, m := range impls {
		if k.w.rel[m] {
			ts = append(ts, target{fn: m})
		}
	}
	k.runAll(fr, s, ts, bs)
}

// funcValue calls a function variable, parameter or field: what is known to be stored in it is followed, anything else is unresolved.
func (k *walker) funcValue(fr *frame, s *st, x *ast.CallExpr, fun ast.Expr, bs []bind) {
	if obj := funcVar(fr.p, fun); obj != nil {
		if ts := k.targetsOf(fr, obj); len(ts) > 0 {
			k.runAll(fr, s, ts, bs)
			return
		}
	}
	k.unresolved(fr, s, x, fun, fr.p.Info.TypeOf(fun), bs)
}

func (k *walker) unresolved(fr *frame, s *st, x *ast.CallExpr, fun ast.Expr, t types.Type, bs []bind) {
	for _, b := range bs {
		k.runAll(fr, s, b.ts, nil)
	}
	if sig, _ := t.(*types.Signature); sig != nil && k.w.syncSig != nil && types.Identical(sig, k.w.syncSig) {
		k.flag(fr, x.Pos(), "sync-alias", "a call with the signature of NextSyncID through an interface or function value: the allocation cannot be located")
	} else if k.w.touchesEmitter(fr.p, x) {
		k.touched++
		k.flag(fr, x.Pos(), "unprovable-call", "a call that passes an event unit to code the tool cannot resolve (interface or function value): it may allocate the sync id")
	} else if s.syncs > 0 && k.w.touchesTx(fr.p, x) {
		k.touched++
		k.flag(fr, x.Pos(), "unprovable-call", "a call that passes a transaction to code the tool cannot resolve (interface or function value), after the sync id allocation")
	}
}

// runAll runs every target from the same entry state and joins what each one leaves.
func (k *walker) runAll(fr *frame, s *st, ts []target, bs []bind) {
	if len(ts) == 0 {
		return
	}
	var out *st
	for _, t := range ts {
		c := s.clone()
		k.invoke(fr, c, t, bs)
		if out == nil {
			out = c
		} else {
			out.join(c)
		}
	}
	*s = *out
}
