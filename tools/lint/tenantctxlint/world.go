package main

import (
	"go/ast"
	"go/token"
	"go/types"
	"path/filepath"

	"github.com/manish96170/draqen-api/tools/lint/typedkit"
)

type kctx struct {
	p   *typedkit.Pkg
	f   *ast.File
	fn  *types.Func // enclosing declared function, nil at package level
	lit bool        // inside a closure
}

// pvar is one package-level variable of the module.
type pvar struct {
	obj     *types.Var
	k       kctx
	pos     token.Pos
	spec    *ast.ValueSpec
	gen     *ast.GenDecl
	idx     int
	written bool
	capable bool
}

type world struct {
	fset  *token.FileSet
	root  string
	mod   string
	start *typedkit.Startup
	tw    *typedkit.World
	vars  map[*types.Var]*pvar
	alias map[types.Object]*pvar
	funcs map[*types.Func]*fnDecl
	tier  map[types.Object]bool
	mut   map[string]bool
	taint map[*types.Func]map[types.Object]bool
	out   []finding
}

type fnDecl struct {
	k    kctx
	decl *ast.FuncDecl
}

func newWorld(tw *typedkit.World, root string) *world {
	return &world{fset: tw.Fset, root: root, mod: tw.Mod, start: typedkit.ComputeStartup(tw), tw: tw, vars: map[*types.Var]*pvar{},
		alias: map[types.Object]*pvar{}, funcs: map[*types.Func]*fnDecl{}, tier: map[types.Object]bool{}, mut: map[string]bool{}, taint: map[*types.Func]map[types.Object]bool{}}
}

func (w *world) add(pos token.Pos, rule, msg string) {
	p := w.fset.Position(pos)
	rel, err := filepath.Rel(w.root, p.Filename)
	if err != nil {
		rel = p.Filename
	}
	w.out = append(w.out, finding{filepath.ToSlash(rel), p.Line, rule, msg})
}

func objOf(k kctx, id *ast.Ident) types.Object {
	if o := k.p.Info.Defs[id]; o != nil {
		return o
	}
	return k.p.Info.Uses[id]
}

func pkgLevel(v *types.Var) bool { return v.Pkg() != nil && v.Parent() == v.Pkg().Scope() }

func (w *world) startup(k kctx) bool { return !k.lit && (k.fn == nil || w.start.Is(k.fn)) }

// index records the package variables and declared functions of every package.
func (w *world) index() {
	for _, p := range w.tw.Pkgs {
		for _, f := range p.Files {
			for _, d := range f.Decls {
				switch x := d.(type) {
				case *ast.FuncDecl:
					if fn, ok := p.Info.Defs[x.Name].(*types.Func); ok {
						w.funcs[fn] = &fnDecl{kctx{p, f, fn, false}, x}
					}
				case *ast.GenDecl:
					w.indexVars(x, kctx{p: p, f: f})
				}
			}
		}
	}
}

func (w *world) indexVars(gd *ast.GenDecl, k kctx) {
	if gd.Tok != token.VAR {
		return
	}
	for _, sp := range gd.Specs {
		vs := sp.(*ast.ValueSpec)
		for i, id := range vs.Names {
			if v, ok := k.p.Info.Defs[id].(*types.Var); ok && id.Name != "_" {
				w.vars[v] = &pvar{obj: v, k: k, pos: id.Pos(), spec: vs, gen: gd, idx: i, capable: w.tenantCapable(v.Type()) || wordsHit(id.Name)}
			}
		}
	}
}
