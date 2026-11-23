package main

import (
	"go/ast"
	"go/types"
)

// scanWrites reports the writes to package-level state in every function body and in closures inside variable initializers.
func (w *world) scanWrites() {
	emit := func(t ast.Expr, at ast.Node, vals []ast.Expr, k kctx, direct bool) {
		if id, ok := ast.Unparen(t).(*ast.Ident); ok && direct {
			if v, ok := objOf(k, id).(*types.Var); ok && !pkgLevel(v) {
				return
			}
		}
		if pv := w.reach(t, k, 0); pv != nil {
			w.write(pv, at, vals, k)
		}
	}
	for _, p := range w.tw.Pkgs {
		for _, f := range p.Files {
			for _, d := range f.Decls {
				switch x := d.(type) {
				case *ast.FuncDecl:
					if x.Body != nil {
						fn, _ := p.Info.Defs[x.Name].(*types.Func)
						w.eachWrite(x.Body, kctx{p, f, fn, false}, emit)
					}
				case *ast.GenDecl:
					w.eachWrite(x, kctx{p: p, f: f}, emit)
				}
			}
		}
	}
}

func (w *world) write(pv *pvar, at ast.Node, vals []ast.Expr, k kctx) {
	pv.written = true
	evidence := pv.capable || nodeEvidence(at)
	for _, v := range vals {
		if t := k.p.Info.Types[v].Type; t != nil && !isContext(t) {
			evidence = evidence || w.tenantCapable(t)
		}
	}
	where := "in a closure"
	switch {
	case k.fn == nil && !k.lit:
		where = "in a variable initializer"
	case k.fn != nil && !k.lit:
		where = "in " + k.fn.Name()
	}
	name := pv.obj.Name()
	switch {
	case evidence:
		w.add(at.Pos(), "tenant-write", "write to package-level "+name+" "+where+" touches request or tenant data; keep it in RequestContext or a tenantcache")
	case !w.startup(k) && w.tainted(at, k):
		w.add(at.Pos(), "pkg-var-written", "write to package-level "+name+" "+where+", fed from a parameter, outside code proved to run only at start-up (init, main and what only they call)")
	}
}
