package main

import (
	"go/ast"
	"go/types"

	"github.com/manish96170/draqen-api/internal/platform/syncid"
	"github.com/manish96170/draqen-api/tools/lint/typedkit"
)

var stmtNames = map[string]bool{"Exec": true, "Query": true, "QueryRow": true, "Queue": true, "CopyFrom": true}

// emitter lists the declared methods of events.Emitter: its only implementation is events.Unit, whose bodies are analysed too.
var emitter = map[string]fx{
	"Emit":      {classes: 1 << syncid.ClassAudit},
	"AuditOnly": {classes: 1 << syncid.ClassAudit},
	"Seal":      {sync: true},
	"Flush":     {sync: true},
}

func (k *walker) isSync(fn *types.Func) bool {
	sig, _ := fn.Type().(*types.Signature)
	return fn.Pkg() != nil && fn.Pkg().Path() == k.w.tw.Mod+modSync && fn.Name() == "NextSyncID" && sig != nil && sig.Recv() == nil
}

// syncRef recognises the import path and member name when the package did not load, so the object is missing.
func (k *walker) syncRef(e ast.Expr) bool {
	path := k.w.tw.Mod + modSync
	switch x := ast.Unparen(e).(type) {
	case *ast.SelectorExpr:
		id, ok := x.X.(*ast.Ident)
		return ok && x.Sel.Name == "NextSyncID" && k.p.PkgOf(id) == path
	case *ast.Ident:
		return x.Name == "NextSyncID" && k.p.Info.Uses[x] == nil && k.p.Info.Defs[x] == nil && typedkit.DotImports(k.f)[path]
	}
	return false
}

func (k *walker) stmtRecv(fn *types.Func) bool {
	path, _ := recvOf(fn)
	return path == k.w.tw.Mod+modDB || path == pgxPath || path == poolPath
}

// stmtMethod: SendBatch is not one (its statements are classified where they are queued).
func (k *walker) stmtMethod(fn *types.Func) bool { return stmtNames[fn.Name()] && k.stmtRecv(fn) }

// effect resolves the call; ok is false for builtins, conversions, library calls and calls with no lock-order effect.
func (k *walker) effect(x *ast.CallExpr) (e fx, ok bool, what string) {
	fun := ast.Unparen(x.Fun)
	if tv, has := k.p.Info.Types[fun]; has && tv.IsType() {
		return fx{}, false, ""
	}
	if l, isLit := fun.(*ast.FuncLit); isLit {
		k.lit(l, true)
		return fx{}, false, ""
	}
	fn := typedkit.CalleeOf(k.p.Info, x.Fun)
	switch {
	case fn == nil && k.syncRef(fun), fn != nil && k.isSync(fn):
		return k.allocation(x), true, "NextSyncID"
	case fn != nil && fn.Name() == "SendBatch" && k.stmtRecv(fn):
		return fx{}, false, ""
	case fn != nil && k.stmtMethod(fn):
		return k.statement(x), true, "a statement"
	case fn != nil && k.w.funcs[fn.Origin()].fd != nil && !isIface(k.p, fun):
		return k.w.sum[fn.Origin()], true, fn.Name()
	case fn != nil && isIface(k.p, fun):
		if path, name := recvOf(fn); path == k.w.tw.Mod+modEvents && name == "Emitter" {
			return emitter[fn.Name()], true, "Emitter." + fn.Name()
		}
		return k.unresolved(x, fun, fn.Type())
	case fn != nil:
		return fx{}, false, ""
	}
	if id, isID := fun.(*ast.Ident); isID {
		if _, bi := k.p.Info.Uses[id].(*types.Builtin); bi {
			return fx{}, false, ""
		}
		if v, isVar := k.p.Info.Uses[id].(*types.Var); isVar && !k.w.opaque[v] && len(k.w.targets[v]) > 0 {
			var r fx
			for _, t := range k.w.targets[v] {
				switch tt := t.(type) {
				case *ast.FuncLit:
					r = r.join(k.litEffect(tt))
				case *types.Func:
					r = r.join(k.w.sum[tt])
				}
			}
			return r, true, id.Name
		}
	}
	return k.unresolved(x, fun, k.p.Info.TypeOf(fun))
}

func isIface(p *typedkit.Pkg, fun ast.Expr) bool {
	s, ok := fun.(*ast.SelectorExpr)
	if !ok {
		return false
	}
	sel := p.Info.Selections[s]
	return sel != nil && types.IsInterface(sel.Recv())
}

// unresolved handles interface dispatch and calls of function values the tool cannot follow.
func (k *walker) unresolved(x *ast.CallExpr, fun ast.Expr, t types.Type) (fx, bool, string) {
	if sig, _ := t.(*types.Signature); sig != nil && k.w.syncSig != nil && types.Identical(sig, k.w.syncSig) {
		k.flag(x.Pos(), "sync-alias", "a call with the signature of NextSyncID through an interface or function value: the allocation cannot be located")
	} else if k.synced && k.touchesTx(x, fun) {
		k.flag(x.Pos(), "unprovable-call", "a call that passes a transaction to code the tool cannot resolve (interface or function value), after the sync id allocation")
	}
	return fx{}, false, ""
}
