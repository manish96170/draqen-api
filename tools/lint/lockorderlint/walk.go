package main

import (
	"go/ast"
	"go/token"
	"go/types"
	"path/filepath"
	"strings"

	"github.com/manish96170/draqen-api/internal/platform/syncid"
	"github.com/manish96170/draqen-api/tools/lint/typedkit"
)

// fx is what a function, closure or statement can do: the lock-order classes it reaches (bit per syncid.Class), whether it allocates
// the sync id, and whether it runs SQL the tool cannot read.
type fx struct {
	classes uint16
	sync    bool
	unk     bool
}

func (e fx) any() bool { return e.classes != 0 || e.sync || e.unk }

func (e fx) join(o fx) fx { return fx{e.classes | o.classes, e.sync || o.sync, e.unk || o.unk} }

func (e fx) names() string {
	var s []string
	for c := syncid.ClassConfig; c < syncid.ClassSync; c++ {
		if e.classes&(1<<c) != 0 {
			s = append(s, c.String())
		}
	}
	if e.unk {
		s = append(s, "unreadable SQL")
	}
	return strings.Join(s, ", ")
}

type walker struct {
	w      *world
	p      *typedkit.Pkg
	f      *ast.File
	fn     *types.Func
	report bool
	acc    fx
	synced bool // the allocation has happened on this path
	ret    bool // synced at some return
	funOf  map[ast.Node]bool
	defers []*ast.CallExpr
}

func (w *world) walkDecl(d decl, report bool) fx {
	k := &walker{w: w, p: d.p, f: d.f, report: report, funOf: map[ast.Node]bool{}}
	k.fn, _ = d.p.Info.Defs[d.fd.Name].(*types.Func)
	k.stmt(d.fd.Body)
	k.runDefers()
	return k.acc
}

func (w *world) walkVars(p *typedkit.Pkg, f *ast.File, gd *ast.GenDecl) {
	k := &walker{w: w, p: p, f: f, report: true, funOf: map[ast.Node]bool{}}
	k.node(gd)
}

func (k *walker) flag(pos token.Pos, rule, msg string) {
	if !k.report {
		return
	}
	ps := k.w.tw.Fset.Position(pos)
	rel, err := filepath.Rel(k.w.root, ps.Filename)
	if err != nil {
		rel = ps.Filename
	}
	k.w.out = append(k.w.out, finding{filepath.ToSlash(rel), ps.Line, rule, msg})
}

// apply records effect e of what at pos: after the allocation only ClassNone statements may run.
func (k *walker) apply(e fx, pos token.Pos, what string) {
	if k.synced && (e.classes != 0 || e.unk) {
		rule, msg := "after-sync", what+" reaches "+e.names()+" after the sync id allocation (lock order step 8 is last)"
		if e.classes == 0 {
			rule, msg = "sql-unprovable", what+" runs SQL that is not a constant after the sync id allocation"
		}
		k.flag(pos, rule, msg)
	}
	k.acc = k.acc.join(e)
	if e.sync {
		k.synced = true
	}
}

func (k *walker) runDefers() {
	k.synced = k.synced || k.ret
	for _, d := range k.defers {
		k.dispatch(d)
	}
}

// stmt walks a statement and reports whether control cannot continue past it.
func (k *walker) stmt(s ast.Stmt) bool {
	switch x := s.(type) {
	case nil:
	case *ast.BlockStmt:
		for _, c := range x.List {
			if k.stmt(c) {
				return true
			}
		}
	case *ast.LabeledStmt:
		return k.stmt(x.Stmt)
	case *ast.ReturnStmt:
		for _, r := range x.Results {
			k.node(r)
		}
		k.ret = k.ret || k.synced
		return true
	case *ast.ExprStmt:
		k.node(x.X)
		if c, ok := ast.Unparen(x.X).(*ast.CallExpr); ok {
			_, isB := k.p.Info.Uses[identOf(c.Fun)].(*types.Builtin)
			return isB && identOf(c.Fun).Name == "panic"
		}
	case *ast.IfStmt:
		k.stmt(x.Init)
		k.node(x.Cond)
		return k.branches([]ast.Stmt{x.Body, x.Else}, x.Else != nil)
	case *ast.ForStmt:
		k.stmt(x.Init)
		k.loop(x.Cond, x.Body, x.Post)
	case *ast.RangeStmt:
		k.node(x.X)
		k.loop(nil, x.Body, nil)
	case *ast.SwitchStmt:
		k.stmt(x.Init)
		k.node(x.Tag)
		return k.clauses(x.Body)
	case *ast.TypeSwitchStmt:
		k.stmt(x.Init)
		k.stmt(x.Assign)
		return k.clauses(x.Body)
	case *ast.SelectStmt:
		return k.clauses(x.Body)
	case *ast.GoStmt:
		k.goStmt(x.Call)
	case *ast.DeferStmt:
		k.argsOf(x.Call)
		k.defers = append(k.defers, x.Call)
	default:
		k.node(s)
	}
	return false
}
