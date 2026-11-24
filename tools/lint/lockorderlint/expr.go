package main

import (
	"go/ast"
	"go/types"
)

// children evaluates the direct sub-expressions of n.
func (k *walker) children(fr *frame, s *st, n ast.Node) {
	ast.Inspect(n, func(m ast.Node) bool {
		if m == nil || m == n {
			return m == n
		}
		if kv, ok := m.(*ast.KeyValueExpr); ok {
			if _, isLit := kv.Value.(*ast.FuncLit); isLit && funcVar(fr.p, kv.Key) != nil {
				return false
			}
		}
		k.expr(fr, s, m)
		return false
	})
}

// expr evaluates an expression in order (operands before the call that uses them). A literal that is not called, stored in a variable or
// field, or handed to a call is conservatively run where it appears.
func (k *walker) expr(fr *frame, s *st, n ast.Node) {
	if n == nil || s.dead {
		return
	}
	k.step()
	switch x := n.(type) {
	case *ast.CallExpr:
		k.call(fr, s, x, true)
	case *ast.FuncLit:
		k.invoke(fr, s, target{lit: x, in: fr.fn, p: fr.p, f: fr.f}, nil)
	case *ast.SelectorExpr:
		k.expr(fr, s, x.X)
		k.ref(fr, s, x, x.Sel)
	case *ast.Ident:
		k.ref(fr, s, x, x)
	default:
		k.children(fr, s, n)
	}
}

// ref flags NextSyncID, and after the allocation a statement method, used as a value instead of called.
func (k *walker) ref(fr *frame, s *st, e ast.Expr, id *ast.Ident) {
	switch o := fr.p.Info.Uses[id].(type) {
	case *types.Func:
		if k.w.isSync(o) {
			k.flag(fr, e.Pos(), "func-value", "NextSyncID used as a value: the order cannot be proven")
		} else if s.syncs > 0 && k.w.stmtMethod(o) {
			k.flag(fr, e.Pos(), "func-value", "statement method used as a value after the sync id allocation")
		}
	case nil:
		if k.w.syncRef(fr.p, fr.f, e) {
			k.flag(fr, e.Pos(), "func-value", "NextSyncID used as a value: the order cannot be proven")
		}
	}
}

func (k *walker) targetsOf(fr *frame, obj types.Object) []target {
	if ts, ok := fr.env[obj]; ok {
		return ts
	}
	var out []target
	seen := map[types.Object]bool{}
	var add func(o types.Object)
	add = func(o types.Object) {
		if seen[o] {
			return
		}
		seen[o] = true
		if k.w.opaque[o] {
			out = nil
			seen[nil] = true
		}
		out = append(out, k.w.targets[o]...)
		for _, a := range k.w.alias[o] {
			add(a)
		}
	}
	add(obj)
	if seen[nil] {
		return nil
	}
	return out
}

type bind struct {
	i  int
	ts []target
}

// functional reports the targets of an argument that is a function value the call may run: a literal, a declared function or a variable
// that holds either.
func (k *walker) functional(fr *frame, a ast.Expr) []target {
	switch x := ast.Unparen(a).(type) {
	case *ast.FuncLit:
		return []target{{lit: x, in: fr.fn, p: fr.p, f: fr.f}}
	case *ast.Ident, *ast.SelectorExpr:
		if obj := funcVar(fr.p, x); obj != nil {
			return k.targetsOf(fr, obj)
		}
		if fn := callee(fr.p.Info, x); fn != nil && k.w.funcs[fn.Origin()].fd != nil {
			return []target{{fn: fn.Origin()}}
		}
	}
	return nil
}

// evalArgs evaluates the receiver and the arguments that are not function values; it returns the function-value arguments as bindings.
func (k *walker) evalArgs(fr *frame, s *st, x *ast.CallExpr) (bs []bind) {
	if sel, ok := ast.Unparen(x.Fun).(*ast.SelectorExpr); ok {
		k.expr(fr, s, sel.X)
	} else if _, isID := ast.Unparen(x.Fun).(*ast.Ident); !isID {
		if _, isLit := ast.Unparen(x.Fun).(*ast.FuncLit); !isLit {
			k.expr(fr, s, x.Fun)
		}
	}
	for i, a := range x.Args {
		if ts := k.functional(fr, a); len(ts) > 0 {
			bs = append(bs, bind{i, ts})
			continue
		}
		k.expr(fr, s, a)
	}
	return bs
}

func (k *walker) bindsOf(fr *frame, x *ast.CallExpr) (bs []bind) {
	for i, a := range x.Args {
		if ts := k.functional(fr, a); len(ts) > 0 {
			bs = append(bs, bind{i, ts})
		}
	}
	return bs
}

func (k *walker) goStmt(fr *frame, s *st, x *ast.CallExpr) {
	k.evalArgs(fr, s, x)
	before, rep := k.touched, k.report
	k.report = false
	sc := s.clone()
	k.call(fr, sc, x, false)
	k.report = rep
	if k.touched > before {
		k.flag(fr, x.Pos(), "goroutine", "a goroutine reaches the lock-order statements or the allocation: its order cannot be proven")
	}
}
