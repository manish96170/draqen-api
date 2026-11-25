package main

import (
	"fmt"
	"go/ast"
	"go/types"
	"os"
	"runtime/debug"
	"sort"
	"strings"

	"github.com/manish96170/draqen-api/tools/lint/typedkit"
)

func inScope(rel string) bool {
	if !strings.HasSuffix(rel, ".go") || strings.HasSuffix(rel, "_test.go") || strings.Contains(rel, "testdata/") {
		return false
	}
	if strings.HasPrefix(rel, "internal/platform/tenantcache/") || strings.HasPrefix(rel, "internal/gen/") {
		return false
	}
	if strings.HasPrefix(rel, "internal/platform/testkit/") || strings.HasPrefix(rel, "internal/testkit/") {
		return false
	}
	return strings.HasPrefix(rel, "internal/") || strings.HasPrefix(rel, "cmd/")
}

func run(root string) (out []finding, err error) {
	defer func() {
		if r := recover(); r != nil {
			if os.Getenv("LINT_TRACE") != "" {
				fmt.Fprintln(os.Stderr, string(debug.Stack()))
			}
			out, err = nil, fmt.Errorf("internal error, refusing to pass: %v", r)
		}
	}()
	tw, err := typedkit.Load(root, inScope)
	if err != nil {
		return nil, err
	}
	if err := typedkit.ComputeStartup(tw).Check(); err != nil {
		return nil, err
	}
	w := collect(tw, root, nil)
	w = collect(tw, root, w.next)
	w.check()
	return dedupe(w.out), nil
}

// collect walks every function body once; the first pass learns which functions refuse their key parameters, the second uses it.
func collect(tw *typedkit.World, root string, ends map[*types.Func]refset) *world {
	w := newWorld(tw, root, ends)
	var fns []*fnInfo
	for _, p := range tw.Pkgs {
		for _, f := range p.Files {
			for _, d := range f.Decls {
				if fd, ok := d.(*ast.FuncDecl); ok {
					if fn, ok := p.Info.Defs[fd.Name].(*types.Func); ok {
						fi := &fnInfo{kctx{p, f, fn, false}, fd, fn}
						w.funcs[fn] = fi
						fns = append(fns, fi)
						w.indexParams(fi)
					}
				}
			}
		}
	}
	for _, fi := range fns {
		w.walkFunc(fi)
	}
	for _, p := range tw.Pkgs {
		for _, f := range p.Files {
			for _, d := range f.Decls {
				if gd, ok := d.(*ast.GenDecl); ok {
					w.decl(gd, refset{}, kctx{p: p, f: f})
				}
			}
		}
	}
	return w
}

func (w *world) indexParams(fi *fnInfo) {
	sig := fi.obj.Type().(*types.Signature)
	for i := 0; i < sig.Params().Len(); i++ {
		w.params[sig.Params().At(i)] = paramRef{fi.obj, i}
	}
	if sig.Variadic() {
		delete(w.params, sig.Params().At(sig.Params().Len()-1))
	}
}

// check flags every access whose key is not proved: map accesses only for maps some code mutates (an unwritten table is a lookup).
func (w *world) check() {
	mutated := map[types.Object]bool{}
	roots := make([]types.Object, len(w.sinks))
	for i, s := range w.sinks {
		if s.mapX != nil {
			if roots[i] = w.rootVar(s.mapX, s.k, 0); roots[i] != nil && s.write && !w.startup(s.k) {
				mutated[roots[i]] = true
			}
		}
	}
	for i, s := range w.sinks {
		if s.key == nil || s.mapX != nil && (roots[i] == nil || !mutated[roots[i]]) {
			continue
		}
		if t := s.keyT; t != nil && t.Underlying() != types.Typ[types.Invalid] && !isStr(t) {
			if !wsScoped(t) {
				w.add(s.k, s.pos, "key-not-string", "cache key of type "+t.String()+" is neither a tenantcache key nor a typed key that starts with the workspace uuid.UUID")
			}
			continue
		}
		if s.callee != nil && w.guardsParam(s.callee, s.idx) {
			if !w.prov(s.key, s.k, map[types.Object]bool{}) {
				w.add(s.k, s.pos, "key-not-tenantcache", "key passed to a cache that is not built by tenantcache.Key or MustKey")
			}
			continue
		}
		if v := w.safe(s.key, s.st, s.k, map[types.Object]bool{}); !v.ok() {
			w.add(s.k, s.pos, v.rule, v.msg)
		}
	}
}

func dedupe(in []finding) (out []finding) {
	seen := map[string]bool{}
	for _, f := range in {
		if !seen[f.String()] {
			seen[f.String()] = true
			out = append(out, f)
		}
	}
	sort.Slice(out, func(i, j int) bool { return out[i].String() < out[j].String() })
	return out
}

// startup reports a write that runs only while the process starts: it builds a table, it does not cache request data.
func (w *world) startup(k kctx) bool {
	return !k.lit && (k.fn == nil || w.start.Is(k.fn))
}

// wsScoped accepts the typed-key contract: a uuid.UUID, or a struct or array whose first member is one (the workspace), or a type
// parameter that the instantiation decides. Anything else (a struct of strings, an int, any) cannot carry the workspace.
func wsScoped(t types.Type) bool {
	if _, ok := t.(*types.TypeParam); ok {
		return true
	}
	if n, ok := t.(*types.Named); ok && n.Obj().Pkg() != nil && n.Obj().Pkg().Path() == "github.com/google/uuid" && n.Obj().Name() == "UUID" {
		return true
	}
	switch u := t.Underlying().(type) {
	case *types.Struct:
		return u.NumFields() > 0 && wsScoped(u.Field(0).Type())
	case *types.Array:
		return wsScoped(u.Elem())
	}
	return false
}
