package main

import (
	"go/ast"
	"go/types"

	"github.com/manish96170/draqen-api/tools/lint/typedkit"
)

const (
	modSync   = "/internal/platform/syncid"
	modDB     = "/internal/platform/db"
	modEvents = "/internal/platform/events"
	pgxPath   = "github.com/jackc/pgx/v5"
	poolPath  = "github.com/jackc/pgx/v5/pgxpool"
)

// index collects the declared functions and, for every local variable of function type, what is assigned to it.
func (w *world) index() {
	for _, p := range w.tw.Pkgs {
		for _, f := range p.Files {
			for _, dc := range f.Decls {
				fd, ok := dc.(*ast.FuncDecl)
				if !ok || fd.Body == nil {
					continue
				}
				if fn, ok := p.Info.Defs[fd.Name].(*types.Func); ok {
					w.funcs[fn] = decl{p, f, fd}
					if fn.Name() == "NextSyncID" && fn.Pkg() != nil && fn.Pkg().Path() == w.tw.Mod+modSync {
						w.syncSig = fn.Type().(*types.Signature)
					}
				}
				ast.Inspect(fd.Body, func(n ast.Node) bool { w.assign(p, n); return true })
			}
		}
	}
}

func (w *world) assign(p *typedkit.Pkg, n ast.Node) {
	var lhs, rhs []ast.Expr
	switch x := n.(type) {
	case *ast.AssignStmt:
		lhs, rhs = x.Lhs, x.Rhs
	case *ast.ValueSpec:
		for _, id := range x.Names {
			lhs = append(lhs, id)
		}
		rhs = x.Values
	default:
		return
	}
	for i, l := range lhs {
		id, ok := ast.Unparen(l).(*ast.Ident)
		if !ok {
			continue
		}
		obj, _ := p.Info.ObjectOf(id).(*types.Var)
		if obj == nil {
			continue
		}
		if _, isFn := obj.Type().Underlying().(*types.Signature); !isFn {
			continue
		}
		if len(rhs) != len(lhs) {
			w.opaque[obj] = true
			continue
		}
		switch r := ast.Unparen(rhs[i]).(type) {
		case *ast.FuncLit:
			w.targets[obj] = append(w.targets[obj], r)
		default:
			if fn := typedkit.CalleeOf(p.Info, r); fn != nil && w.funcs[fn.Origin()].fd != nil {
				w.targets[obj] = append(w.targets[obj], fn.Origin())
			} else {
				w.opaque[obj] = true
			}
		}
	}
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
