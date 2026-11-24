package main

import (
	"go/ast"
	"go/types"

	"github.com/manish96170/draqen-api/tools/lint/typedkit"
)

// node walks the expressions below n in evaluation order (operands before the call that uses them).
func (k *walker) node(n ast.Node) {
	switch x := n.(type) {
	case nil:
		return
	case *ast.FuncLit:
		k.lit(x, false)
		return
	case *ast.CallExpr:
		k.argsOf(x)
		k.dispatch(x)
		return
	case *ast.SelectorExpr:
		k.node(x.X)
		k.ref(x, x.Sel)
		return
	case *ast.Ident:
		k.ref(x, x)
		return
	}
	ast.Inspect(n, func(m ast.Node) bool {
		if m != n && m != nil {
			k.node(m)
			return false
		}
		return m != nil
	})
}

// argsOf evaluates the receiver and arguments of a call; a closure given to the transaction wrapper of the db package is a new
// transaction and starts clean.
func (k *walker) argsOf(x *ast.CallExpr) {
	fun := ast.Unparen(x.Fun)
	k.funOf[fun] = true
	switch f := fun.(type) {
	case *ast.SelectorExpr:
		k.funOf[f.Sel] = true
		k.node(f.X)
	case *ast.FuncLit, *ast.Ident:
	default:
		k.node(f)
	}
	fn := typedkit.CalleeOf(k.p.Info, x.Fun)
	fresh := fn != nil && fn.Pkg() != nil && fn.Pkg().Path() == k.w.tw.Mod+modDB && fn.Name() == "WithTx"
	for _, a := range x.Args {
		if l, ok := ast.Unparen(a).(*ast.FuncLit); ok && fresh {
			k.fresh(l)
			continue
		}
		k.node(a)
	}
}

func (k *walker) fresh(l *ast.FuncLit) {
	sub := *k
	sub.synced, sub.ret, sub.acc, sub.defers = false, false, fx{}, nil
	sub.stmt(l.Body)
	sub.runDefers()
	k.w.litSum[l] = sub.acc
}

// lit walks a closure in place and caches what it can do (for calls through the variable that holds it).
func (k *walker) lit(l *ast.FuncLit, invoked bool) {
	sub := *k
	sub.acc, sub.ret, sub.defers = fx{}, false, nil
	sub.stmt(l.Body)
	sub.runDefers()
	k.w.litSum[l] = sub.acc
	k.acc = k.acc.join(sub.acc)
	k.synced = k.synced || sub.synced || sub.ret
}

func (k *walker) litEffect(l *ast.FuncLit) fx {
	if e, ok := k.w.litSum[l]; ok {
		return e
	}
	sub := *k
	sub.report, sub.synced, sub.ret, sub.acc, sub.defers = false, false, false, fx{}, nil
	sub.stmt(l.Body)
	sub.runDefers()
	k.w.litSum[l] = sub.acc
	return sub.acc
}

// ref flags NextSyncID, and after the allocation a statement method, used as a value.
func (k *walker) ref(e ast.Expr, id *ast.Ident) {
	if k.funOf[e] || k.funOf[id] {
		return
	}
	if fn, _ := k.p.Info.Uses[id].(*types.Func); fn != nil && k.isSync(fn) || k.syncRef(e) {
		k.flag(e.Pos(), "func-value", "NextSyncID used as a value: the order cannot be proven")
		return
	}
	if fn, _ := k.p.Info.Uses[id].(*types.Func); fn != nil && k.synced && k.stmtMethod(fn) {
		k.flag(e.Pos(), "func-value", "statement method used as a value after the sync id allocation")
	}
}

// dispatch resolves one call and applies its effect.
func (k *walker) dispatch(x *ast.CallExpr) {
	if e, ok, what := k.effect(x); ok {
		k.apply(e, x.Pos(), what)
	}
}

func (k *walker) goStmt(x *ast.CallExpr) {
	k.argsOf(x)
	var e fx
	if l, ok := ast.Unparen(x.Fun).(*ast.FuncLit); ok {
		e = k.litEffect(l)
	} else if r, ok, _ := k.effect(x); ok {
		e = r
	}
	if e.any() {
		k.flag(x.Pos(), "goroutine", "a goroutine reaches the lock-order statements ("+e.names()+") or the allocation: its order cannot be proven")
	}
}
