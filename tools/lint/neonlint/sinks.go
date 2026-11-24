package main

import (
	"go/ast"
	"go/types"
	"strings"

	"github.com/manish96170/draqen-api/tools/lint/typedkit"
)

var sinkNames = map[string]bool{"Exec": true, "Query": true, "QueryRow": true, "Queue": true, "ExecContext": true, "QueryContext": true,
	"QueryRowContext": true}

const sqlbPath = "/internal/platform/sqlb"

// sqlIndex returns which argument of call is SQL text. A sink is a method named Exec/Query/QueryRow/Queue... (pgx, the db package, any
// interface or wrapper; resolved by signature: its first string parameter), or a function recorded in r.wrap as passing a parameter on
// to such a sink, so helper flows are checked at their call sites.
func (r *run) sqlIndex(p *typedkit.Pkg, call *ast.CallExpr) (int, bool) {
	var id *ast.Ident
	switch f := call.Fun.(type) {
	case *ast.SelectorExpr:
		id = f.Sel
	case *ast.Ident:
		id = f
	default:
		return 0, false
	}
	fn, _ := p.Info.Uses[id].(*types.Func)
	if fn == nil {
		if sinkNames[id.Name] {
			for i, a := range call.Args {
				if tv, ok := p.Info.Types[a]; ok && (tv.Type == nil || strings.Contains(tv.Type.String(), "string") || tv.Type.String() == "invalid type") {
					return i, true
				}
			}
		}
		return 0, false
	}
	if i, ok := r.wrap[fn]; ok && i < len(call.Args) {
		return i, true
	}
	if !r.isDBSink(fn) {
		return 0, false
	}
	sig := fn.Type().(*types.Signature)
	for i := 0; i < sig.Params().Len() && i < len(call.Args); i++ {
		if b, ok := sig.Params().At(i).Type().Underlying().(*types.Basic); ok && b.Kind() == types.String {
			return i, true
		}
	}
	return 0, false
}

// isDBSink: a method named like an execution call that belongs to pgx, database/sql or the platform db package. An unrelated type's
// Exec (a logger, a shell runner) is not SQL.
func (r *run) isDBSink(fn *types.Func) bool {
	if !sinkNames[fn.Name()] || fn.Pkg() == nil {
		return false
	}
	pth := fn.Pkg().Path()
	return strings.HasPrefix(pth, pgxPrefix) || pth == "database/sql" || strings.HasSuffix(pth, "/internal/platform/db")
}

// wrappers finds helper functions whose string parameter flows straight into a sink, to a fixpoint (a wrapper of a wrapper counts).
func (r *run) wrappers(tw *typedkit.World) {
	r.wrap, r.params = map[*types.Func]int{}, map[types.Object]bool{}
	for changed := true; changed; {
		changed = false
		for _, p := range tw.Pkgs {
			for _, f := range p.Files {
				for _, d := range f.Decls {
					fd, ok := d.(*ast.FuncDecl)
					if !ok || fd.Body == nil {
						continue
					}
					fn, _ := p.Info.Defs[fd.Name].(*types.Func)
					if fn == nil {
						continue
					}
					ast.Inspect(fd.Body, func(n ast.Node) bool {
						call, ok := n.(*ast.CallExpr)
						if !ok {
							return true
						}
						if i, ok := r.sqlIndex(p, call); ok {
							if id, ok := call.Args[i].(*ast.Ident); ok {
								if pos := paramPos(p, fd, id); pos >= 0 {
									if _, seen := r.wrap[fn]; !seen {
										r.wrap[fn], changed = pos, true
									}
									r.params[p.Info.Uses[id]] = true
								}
							}
						}
						return true
					})
				}
			}
		}
	}
}

func paramPos(p *typedkit.Pkg, fd *ast.FuncDecl, id *ast.Ident) int {
	obj, pos := p.Info.Uses[id], 0
	for _, fld := range fd.Type.Params.List {
		for _, nm := range fld.Names {
			if p.Info.Defs[nm] == obj && obj != nil {
				return pos
			}
			pos++
		}
	}
	return -1
}

func (r *run) isWrapper(fn *types.Func) bool { _, ok := r.wrap[fn]; return ok }
