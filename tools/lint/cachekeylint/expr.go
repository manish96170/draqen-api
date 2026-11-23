package main

import (
	"go/ast"
	"go/token"
	"go/types"
)

// scan visits every expression under n, recording calls, escapes and cache accesses with the refusals proved at that point.
func (w *world) scan(n ast.Node, st refset, k kctx) {
	if n == nil {
		return
	}
	asFun := map[ast.Node]bool{}
	ast.Inspect(n, func(m ast.Node) bool {
		switch x := m.(type) {
		case *ast.FuncLit:
			lk := k
			lk.lit = true
			w.stmts(x.Body.List, st, lk)
			return false
		case *ast.CallExpr:
			f := ast.Unparen(x.Fun)
			asFun[f] = true
			if s, ok := f.(*ast.SelectorExpr); ok {
				asFun[s.Sel] = true
			}
			w.call(x, st, k)
		case *ast.IndexExpr:
			w.index(x, st, k)
		case *ast.SelectorExpr:
			if !asFun[x] {
				w.methodValue(x, k)
			}
		case *ast.Ident:
			if fn, ok := k.p.Info.Uses[x].(*types.Func); ok && !asFun[x] {
				w.escaped[fn.Origin()] = true
			}
		}
		return true
	})
}

func (w *world) call(x *ast.CallExpr, st refset, k kctx) {
	info := k.p.Info
	if id, ok := ast.Unparen(x.Fun).(*ast.Ident); ok {
		if b, ok := info.Uses[id].(*types.Builtin); ok && (b.Name() == "delete" || b.Name() == "clear") && len(x.Args) > 0 {
			s := sink{pos: x.Pos(), st: st, k: k, mapX: x.Args[0], write: true}
			if b.Name() == "delete" && len(x.Args) == 2 {
				s.key, s.keyT = x.Args[1], mapKey(info, x.Args[0])
			}
			w.sinks = append(w.sinks, s)
		}
	}
	fn, sel := callee(info, x.Fun)
	if fn == nil {
		return
	}
	fn = fn.Origin()
	w.sites[fn] = append(w.sites[fn], site{x, st, k})
	if sel == nil {
		return
	}
	if types.IsInterface(sel.Recv()) {
		w.iface[fn.Name()] = true
	}
	if !w.shaped(sel.Recv()) {
		return
	}
	if i, ok := keyedParam(fn); ok && i < len(x.Args) {
		p := fn.Type().(*types.Signature).Params().At(i).Type()
		if types.IsInterface(p) {
			p = k.p.Info.Types[x.Args[i]].Type
		}
		w.sinks = append(w.sinks, sink{pos: x.Pos(), key: x.Args[i], keyT: p, st: st, k: k, callee: fn, idx: i})
	}
}

func (w *world) index(x *ast.IndexExpr, st refset, k kctx) {
	if t := mapKey(k.p.Info, x.X); t != nil {
		w.sinks = append(w.sinks, sink{pos: x.Pos(), key: x.Index, keyT: t, st: st, k: k, mapX: x.X, write: w.writes[x]})
	}
}

// methodValue rejects a cache method taken as a value: the call through the value cannot be tied to its key.
func (w *world) methodValue(x *ast.SelectorExpr, k kctx) {
	sel := k.p.Info.Selections[x]
	if sel == nil || sel.Kind() != types.MethodVal || !w.shaped(sel.Recv()) {
		return
	}
	if fn, ok := sel.Obj().(*types.Func); ok {
		if _, keyed := keyedParam(fn); keyed {
			w.add(k, x.Pos(), "cache-method-value", "cache method "+fn.Name()+" taken as a value; call it directly so the key is checked")
		}
	}
}

// seed records the keys of a map literal stored into dst; they count only when dst is a map the program mutates.
func (w *world) seed(dst, v ast.Expr, k kctx) {
	if u, ok := ast.Unparen(v).(*ast.UnaryExpr); ok && u.Op == token.AND {
		v = u.X
	}
	lit, ok := ast.Unparen(v).(*ast.CompositeLit)
	if !ok {
		return
	}
	t := k.p.Info.Types[lit].Type
	if t == nil {
		return
	}
	m, ok := t.Underlying().(*types.Map)
	if !ok {
		return
	}
	for _, el := range lit.Elts {
		if kv, ok := el.(*ast.KeyValueExpr); ok {
			w.sinks = append(w.sinks, sink{pos: kv.Pos(), key: kv.Key, keyT: m.Key(), st: refset{}, k: k, mapX: dst})
		}
	}
}

func mapKey(info *types.Info, e ast.Expr) types.Type {
	t := info.Types[e].Type
	if t == nil {
		return nil
	}
	if m, ok := t.Underlying().(*types.Map); ok {
		return m.Key()
	}
	return nil
}

// callee resolves the function a call names and, for a method, its selection (also through embedding and generics).
func callee(info *types.Info, fun ast.Expr) (*types.Func, *types.Selection) {
	switch f := ast.Unparen(fun).(type) {
	case *ast.Ident:
		fn, _ := info.Uses[f].(*types.Func)
		return fn, nil
	case *ast.SelectorExpr:
		if s := info.Selections[f]; s != nil {
			fn, _ := s.Obj().(*types.Func)
			return fn, s
		}
		fn, _ := info.Uses[f.Sel].(*types.Func)
		return fn, nil
	case *ast.IndexExpr:
		return callee(info, f.X)
	}
	return nil, nil
}
