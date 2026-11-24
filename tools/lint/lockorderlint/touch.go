package main

import (
	"go/ast"
	"go/types"

	"github.com/manish96170/draqen-api/tools/lint/typedkit"
)

// touchesEmitter: the call receives an events.Unit or a value of the events.Emitter interface, the only things that can reach Seal.
func (w *world) touchesEmitter(p *typedkit.Pkg, x *ast.CallExpr) bool {
	es := append([]ast.Expr{}, x.Args...)
	if s, ok := ast.Unparen(x.Fun).(*ast.SelectorExpr); ok {
		es = append(es, s.X)
	}
	for _, e := range es {
		t := p.Info.TypeOf(e)
		if pt, ok := t.(*types.Pointer); ok {
			t = pt.Elem()
		}
		if n, ok := t.(*types.Named); ok && n.Obj().Pkg() != nil && n.Obj().Pkg().Path() == w.tw.Mod+modEvents && (n.Obj().Name() == "Unit" || n.Obj().Name() == "Emitter") {
			return true
		}
	}
	return false
}

func takesContext(fn *types.Func) bool {
	sig, _ := fn.Type().(*types.Signature)
	if sig == nil || sig.Params().Len() == 0 {
		return false
	}
	n, ok := sig.Params().At(0).Type().(*types.Named)
	return ok && n.Obj().Pkg() != nil && n.Obj().Pkg().Path() == "context" && n.Obj().Name() == "Context"
}
