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

	"github.com/manish96170/draqen-api/tools/lint/typedkit"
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

type decl struct {
	p  *typedkit.Pkg
	f  *ast.File
	fd *ast.FuncDecl
}

type world struct {
	tw      *typedkit.World
	root    string
	funcs   map[*types.Func]decl
	sum     map[*types.Func]fx
	litSum  map[*ast.FuncLit]fx
	targets map[types.Object][]any // *ast.FuncLit or *types.Func
	opaque  map[types.Object]bool  // a variable that is also assigned something the tool cannot resolve
	syncSig *types.Signature
	out     []finding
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
	abs, _ := filepath.Abs(root)
	w := &world{tw: tw, root: abs, funcs: map[*types.Func]decl{}, sum: map[*types.Func]fx{}, targets: map[types.Object][]any{}, opaque: map[types.Object]bool{}}
	w.index()
	for changed, n := true, 0; changed && n < 50; n++ {
		changed, w.litSum = false, map[*ast.FuncLit]fx{}
		for fn, d := range w.funcs {
			if e := w.walkDecl(d, false); e != w.sum[fn] {
				w.sum[fn], changed = e, true
			}
		}
	}
	w.litSum = map[*ast.FuncLit]fx{}
	for _, p := range tw.Pkgs {
		for _, f := range p.Files {
			for _, dc := range f.Decls {
				switch d := dc.(type) {
				case *ast.FuncDecl:
					if fn, _ := p.Info.Defs[d.Name].(*types.Func); fn != nil && d.Body != nil {
						w.walkDecl(w.funcs[fn], true)
					}
				case *ast.GenDecl:
					w.walkVars(p, f, d)
				}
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

func dedupe(in []finding) []finding {
	var out []finding
	for i, f := range in {
		if i == 0 || f != in[i-1] {
			out = append(out, f)
		}
	}
	return out
}
