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
	fn  *types.Func // the enclosing declared function, nil at package level
	lit bool        // inside a closure
}

type fnInfo struct {
	k    kctx
	decl *ast.FuncDecl
	obj  *types.Func
}

type site struct {
	call *ast.CallExpr
	st   refset
	k    kctx
}

type asg struct {
	e ast.Expr
	k kctx
}

type sink struct {
	pos    token.Pos
	key    ast.Expr
	keyT   types.Type
	st     refset
	k      kctx
	mapX   ast.Expr // the map expression of a map sink, nil for a method sink
	write  bool
	callee *types.Func // set for a call of a cache method with a visible body
	idx    int
}

// world is the whole-program view built while the function bodies are walked: call sites, assignments and the sinks.
type world struct {
	fset    *token.FileSet
	root    string
	mod     string
	start   *typedkit.Startup
	funcs   map[*types.Func]*fnInfo
	sites   map[*types.Func][]site
	escaped map[*types.Func]bool
	iface   map[string]bool
	assigns map[types.Object][]asg
	bad     map[types.Object]bool
	rkey    map[types.Object]asg
	errOf   map[types.Object]types.Object
	writes  map[ast.Expr]bool
	sinks   []sink
	out     []finding
	params  map[types.Object]paramRef
	ends    map[*types.Func]refset // refusals standing at the end of each function body (previous pass)
	next    map[*types.Func]refset
	shape   map[types.Type]bool
}

type paramRef struct {
	fn  *types.Func
	idx int
}

func newWorld(tw *typedkit.World, root string, ends map[*types.Func]refset) *world {
	return &world{ends: ends, next: map[*types.Func]refset{}, fset: tw.Fset, mod: tw.Mod, start: typedkit.ComputeStartup(tw), root: root, funcs: map[*types.Func]*fnInfo{}, sites: map[*types.Func][]site{}, escaped: map[*types.Func]bool{},
		iface: map[string]bool{}, assigns: map[types.Object][]asg{}, bad: map[types.Object]bool{}, rkey: map[types.Object]asg{},
		errOf: map[types.Object]types.Object{}, writes: map[ast.Expr]bool{}, params: map[types.Object]paramRef{}, shape: map[types.Type]bool{}}
}

// refset maps a key variable to true (refused: not an error key here) or false (known to be an error key here). It is never mutated.
type refset map[types.Object]bool

func (s refset) with(m map[types.Object]bool) refset {
	if len(m) == 0 {
		return s
	}
	n := make(refset, len(s)+len(m))
	for k, v := range s {
		n[k] = v
	}
	for k, v := range m {
		n[k] = v
	}
	return n
}

func (s refset) minus(objs ...map[types.Object]bool) refset {
	n := make(refset, len(s))
	for k, v := range s {
		n[k] = v
	}
	for _, m := range objs {
		for o := range m {
			delete(n, o)
		}
	}
	return n
}

func (w *world) add(k kctx, pos token.Pos, rule, msg string) {
	p := w.fset.Position(pos)
	rel, err := filepath.Rel(w.root, p.Filename)
	if err != nil {
		rel = p.Filename
	}
	rel = filepath.ToSlash(rel)
	w.out = append(w.out, finding{rel, p.Line, rule, msg})
}

func objOf(k kctx, id *ast.Ident) types.Object {
	if o := k.p.Info.Defs[id]; o != nil {
		return o
	}
	return k.p.Info.Uses[id]
}
