package main

import (
	"go/ast"
	"go/token"
	"go/types"
)

func (w *world) assign(x *ast.AssignStmt, st refset, k kctx) refset {
	for _, l := range x.Lhs {
		w.markWrite(l)
	}
	w.scan(x, st, k)
	pair := len(x.Lhs) == len(x.Rhs) && (x.Tok == token.ASSIGN || x.Tok == token.DEFINE)
	for i, l := range x.Lhs {
		id, ok := ast.Unparen(l).(*ast.Ident)
		if !ok {
			continue
		}
		o := objOf(k, id)
		if o == nil {
			continue
		}
		st = st.minus(map[types.Object]bool{o: true})
		if !pair {
			w.bad[o] = true
			continue
		}
		w.assigns[o] = append(w.assigns[o], asg{x.Rhs[i], k})
		w.seed(l, x.Rhs[i], k)
		if r, ok := ast.Unparen(x.Rhs[i]).(*ast.Ident); ok {
			if v, ok := st[objOf(k, r)]; ok {
				st = st.with(map[types.Object]bool{o: v})
			}
		}
		if name, call := guardCall(k, x.Rhs[i]); name == "Guard" && len(call.Args) == 1 {
			if a, ok := ast.Unparen(call.Args[0]).(*ast.Ident); ok {
				w.errOf[o] = objOf(k, a)
			}
		}
	}
	w.callGuards(x, k)
	if pair {
		for i, l := range x.Lhs {
			if _, isID := ast.Unparen(l).(*ast.Ident); !isID {
				w.seed(l, x.Rhs[i], k)
			}
		}
	}
	return st
}

func (w *world) decl(d ast.Decl, st refset, k kctx) {
	gd, ok := d.(*ast.GenDecl)
	if !ok || gd.Tok != token.VAR {
		return
	}
	for _, sp := range gd.Specs {
		vs := sp.(*ast.ValueSpec)
		w.scan(vs, st, k)
		for i, id := range vs.Names {
			o := objOf(k, id)
			switch {
			case o == nil:
			case len(vs.Values) == len(vs.Names):
				w.assigns[o] = append(w.assigns[o], asg{vs.Values[i], k})
				w.seed(id, vs.Values[i], k)
			default:
				w.bad[o] = true
			}
		}
	}
}

// markWrite records the map index expressions on the left of an assignment: they mutate the map they index.
func (w *world) markWrite(e ast.Expr) {
	for {
		switch x := e.(type) {
		case *ast.ParenExpr:
			e = x.X
		case *ast.StarExpr:
			e = x.X
		case *ast.SelectorExpr:
			e = x.X
		case *ast.IndexExpr:
			w.writes[x] = true
			e = x.X
		default:
			return
		}
	}
}

// callGuards reads `.., err := f(k)` where f refuses its key parameter and returns the refusal: `if err != nil { return }` then
// refuses k in the caller as well.
func (w *world) callGuards(x *ast.AssignStmt, k kctx) {
	if len(x.Rhs) != 1 || len(x.Lhs) < 2 {
		return
	}
	call, ok := ast.Unparen(x.Rhs[0]).(*ast.CallExpr)
	last, isID := ast.Unparen(x.Lhs[len(x.Lhs)-1]).(*ast.Ident)
	if !ok || !isID {
		return
	}
	fn, _ := callee(k.p.Info, call.Fun)
	if fn == nil {
		return
	}
	for i, a := range call.Args {
		if id, ok := ast.Unparen(a).(*ast.Ident); ok && w.guardsParam(fn.Origin(), i) {
			if o, eo := objOf(k, id), objOf(k, last); o != nil && eo != nil {
				w.errOf[eo] = o
			}
		}
	}
}

// guardsParam reports whether fn refuses error keys passed as parameter i on every path past its guard (previous pass).
func (w *world) guardsParam(fn *types.Func, i int) bool {
	sig := fn.Type().(*types.Signature)
	if i >= sig.Params().Len() || w.ends[fn] == nil {
		return false
	}
	v, ok := w.ends[fn][sig.Params().At(i)]
	return ok && v
}
