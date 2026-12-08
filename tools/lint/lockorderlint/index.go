package main

import (
	"go/ast"
	"go/types"

	"github.com/manish96170/draqen-api/tools/lint/typedkit"
)

const (
	modSync  = "/internal/platform/syncid"
	modDB    = "/internal/platform/db"
	pgxPath  = "github.com/jackc/pgx/v5"
	poolPath = "github.com/jackc/pgx/v5/pgxpool"
	maxDepth = 24
	// maxBudget bounds the steps of one build configuration; exceeding it fails closed. The binaries of F00-U24 (a worker that subscribes through
	// the queue interface and runs the relay) took the walk to about 4.5 million steps, past the former bound of 3 million, so the bound is raised, not removed. F00-U119 wires the DLQ recorder, the flags source and the catch-up loop into the binaries (and the ops
	// build tag doubles the configurations), which took it past 10 million; it is raised again.
	maxBudget = 24_000_000
)

type decl struct {
	p  *typedkit.Pkg
	f  *ast.File
	fd *ast.FuncDecl
}

// target is what a function-typed variable or field may hold: a literal (with its package and file) or a declared function.
type target struct {
	lit *ast.FuncLit
	fn  *types.Func
	in  *types.Func // the declared function a literal appears in
	p   *typedkit.Pkg
	f   *ast.File
}

type world struct {
	tw      *typedkit.World
	root    string
	funcs   map[*types.Func]decl
	targets map[types.Object][]target
	opaque  map[types.Object]bool
	alias   map[types.Object][]types.Object
	named   []*types.Named
	impls   map[string][]*types.Func
	rel     map[*types.Func]bool
	strict  map[*types.Func]bool
	syncSig *types.Signature
	out     []finding
}

func (w *world) index() {
	for _, p := range w.tw.Pkgs {
		for _, f := range p.Files {
			for _, dc := range f.Decls {
				if gd, ok := dc.(*ast.GenDecl); ok {
					ast.Inspect(gd, func(n ast.Node) bool { w.assign(p, f, nil, n); return true })
					continue
				}
				fd, ok := dc.(*ast.FuncDecl)
				if !ok || fd.Body == nil {
					continue
				}
				fn, _ := p.Info.Defs[fd.Name].(*types.Func)
				if fn != nil {
					w.funcs[fn] = decl{p, f, fd}
					if fn.Name() == "NextSyncID" && fn.Pkg() != nil && fn.Pkg().Path() == w.tw.Mod+modSync {
						w.syncSig = fn.Type().(*types.Signature)
					}
				}
				ast.Inspect(fd.Body, func(n ast.Node) bool { w.assign(p, f, fn, n); return true })
			}
		}
		if p.Types == nil {
			continue
		}
		for _, n := range p.Types.Scope().Names() {
			if tn, ok := p.Types.Scope().Lookup(n).(*types.TypeName); ok {
				if nt, ok := tn.Type().(*types.Named); ok && !types.IsInterface(nt) && nt.TypeParams().Len() == 0 {
					w.named = append(w.named, nt)
				}
			}
		}
	}
	w.relevance()
}

// funcVar returns the variable or struct field an expression names when it has a function type.
func funcVar(p *typedkit.Pkg, e ast.Expr) types.Object {
	var obj types.Object
	switch x := ast.Unparen(e).(type) {
	case *ast.Ident:
		obj = p.Info.ObjectOf(x)
	case *ast.SelectorExpr:
		obj = p.Info.ObjectOf(x.Sel)
	}
	if v, ok := obj.(*types.Var); ok {
		if _, isFn := v.Type().Underlying().(*types.Signature); isFn {
			return v
		}
	}
	return nil
}

func (w *world) bind(p *typedkit.Pkg, f *ast.File, in *types.Func, obj types.Object, rhs ast.Expr) {
	switch r := ast.Unparen(rhs).(type) {
	case *ast.FuncLit:
		w.targets[obj] = append(w.targets[obj], target{lit: r, in: in, p: p, f: f})
	default:
		if src := funcVar(p, r); src != nil {
			w.alias[obj] = append(w.alias[obj], src)
		} else if fn := callee(p.Info, r); fn != nil && w.funcs[fn.Origin()].fd != nil {
			w.targets[obj] = append(w.targets[obj], target{fn: fn.Origin()})
		} else {
			w.opaque[obj] = true
		}
	}
}

// assign records, for every variable and struct field of function type, what is assigned to it anywhere in the module.
func (w *world) assign(p *typedkit.Pkg, f *ast.File, in *types.Func, n ast.Node) {
	switch x := n.(type) {
	case *ast.AssignStmt:
		for i, l := range x.Lhs {
			if obj := funcVar(p, l); obj != nil {
				if len(x.Rhs) != len(x.Lhs) {
					w.opaque[obj] = true
				} else {
					w.bind(p, f, in, obj, x.Rhs[i])
				}
			}
		}
	case *ast.ValueSpec:
		for i, id := range x.Names {
			if obj := funcVar(p, id); obj != nil && i < len(x.Values) {
				w.bind(p, f, in, obj, x.Values[i])
			}
		}
	case *ast.KeyValueExpr:
		if obj := funcVar(p, x.Key); obj != nil {
			w.bind(p, f, in, obj, x.Value)
		}
	}
}
