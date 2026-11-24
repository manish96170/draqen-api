package main

import (
	"fmt"
	"go/ast"
	"go/types"
	"path/filepath"
	"sort"
	"strings"

	"github.com/manish96170/draqen-api/tools/lint/typedkit"
)

func analyseWorld(tw *typedkit.World, errs map[string][]string, root, cfg string) ([]finding, []unan, int) {
	var un []unan
	for dir, es := range errs {
		un = append(un, unan{"package", dir + " [" + cfg + "]", fmt.Sprintf("%d type errors, first: %s", len(es), strings.ReplaceAll(es[0], root+"/", ""))})
	}
	abs, _ := filepath.Abs(root)
	w := &world{tw: tw, root: abs, funcs: map[*types.Func]decl{}, targets: map[types.Object][]target{}, opaque: map[types.Object]bool{},
		alias: map[types.Object][]types.Object{}, impls: map[string][]*types.Func{}, rel: map[*types.Func]bool{}, strict: map[*types.Func]bool{}}
	w.index()
	k := &walker{w: w, report: true, stack: map[any]bool{}, memo: map[memoKey]*st{}, sum: map[any]*st{}}
	roots := 0
	for _, p := range tw.Pkgs {
		for _, f := range p.Files {
			for _, dc := range f.Decls {
				switch d := dc.(type) {
				case *ast.FuncDecl:
					if fn, _ := p.Info.Defs[d.Name].(*types.Func); fn != nil && d.Body != nil && w.rel[fn] && p.Path != tw.Mod+modSync {
						k.root(&frame{p: p, f: f, fn: fn, env: map[types.Object][]target{}}, d.Body)
						roots++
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
	return w.out, append(un, k.un...), roots
}

func sortFindings(out []finding) []finding {
	sort.Slice(out, func(i, j int) bool {
		a, b := out[i], out[j]
		if a.File != b.File {
			return a.File < b.File
		}
		if a.Line != b.Line {
			return a.Line < b.Line
		}
		return a.Rule+a.Msg < b.Rule+b.Msg
	})
	return out
}
