package main

import (
	"fmt"
	"go/ast"
	"go/types"
	"os"
	"path/filepath"
	"runtime/debug"
	"sort"
	"strings"
)

func inScope(rel string) bool {
	if !strings.HasSuffix(rel, ".go") || strings.HasSuffix(rel, "_test.go") || strings.Contains(rel, "testdata/") {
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
	tw, err := load(root)
	if err != nil {
		return nil, err
	}
	abs, _ := filepath.Abs(root)
	w := &world{tw: tw, root: abs, funcs: map[*types.Func]decl{}, targets: map[types.Object][]target{}, opaque: map[types.Object]bool{},
		alias: map[types.Object][]types.Object{}, impls: map[string][]*types.Func{}, rel: map[*types.Func]bool{}}
	w.index()
	k := &walker{w: w, report: true, stack: map[any]bool{}, memo: map[memoKey]*st{}}
	for _, p := range tw.Pkgs {
		for _, f := range p.Files {
			for _, dc := range f.Decls {
				switch d := dc.(type) {
				case *ast.FuncDecl:
					if fn, _ := p.Info.Defs[d.Name].(*types.Func); fn != nil && d.Body != nil && w.rel[fn] && p.Path != tw.Mod+modSync {
						k.root(&frame{p: p, f: f, fn: fn, env: map[types.Object][]target{}}, d.Body)
					}
				case *ast.GenDecl:
					k.root(&frame{p: p, f: f, env: map[types.Object][]target{}}, d)
				}
			}
		}
	}
	for _, ts := range w.targets {
		for _, t := range ts {
			if t.lit != nil {
				k.root(&frame{p: t.p, f: t.f, fn: t.in, env: map[types.Object][]target{}}, t.lit.Body)
			}
		}
	}
	sort.Slice(w.out, func(i, j int) bool {
		a, b := w.out[i], w.out[j]
		if a.File != b.File {
			return a.File < b.File
		}
		if a.Line != b.Line {
			return a.Line < b.Line
		}
		return a.Rule+a.Msg < b.Rule+b.Msg
	})
	return dedupe(w.out), nil
}

// root walks one declaration or literal from a clean state, as an entry point nothing else calls.
func (k *walker) root(fr *frame, n ast.Node) {
	s := &st{}
	switch x := n.(type) {
	case *ast.BlockStmt:
		k.block(fr, s, x.List)
		if !s.dead {
			k.exit(fr, s, false)
		}
	case *ast.GenDecl:
		k.genDecl(fr, s, x)
	}
}

func dedupe(in []finding) []finding {
	var out []finding
	for i, f := range in {
		if i == 0 || f != in[i-1] {
			out = append(out, f)
		}
	}
	return out
}
