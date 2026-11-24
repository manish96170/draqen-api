package main

import (
	"go/ast"
	gotoken "go/token"
	"go/types"
	"strings"

	"github.com/manish96170/draqen-api/tools/lint/typedkit"
)

const dynMsg = "SQL passed to an execution call is not provably constant, so it cannot be checked for session state (use a constant, a single-assignment constant, sqlb.Bind, or a constant-headed concatenation)"

var safeHeads = map[string]bool{"select": true, "insert": true, "update": true, "delete": true, "with": true, "create": true, "alter": true,
	"drop": true, "truncate": true, "values": true}

func (r *run) scanFile(fset *gotoken.FileSet, p *typedkit.Pkg, f *ast.File, rel string) {
	r.indexAssigns(p, f)
	strong, done := map[ast.Expr]bool{}, map[ast.Expr]bool{}
	line := func(e ast.Expr) int { return fset.Position(e.Pos()).Line }
	report := func(e ast.Expr, text string, weakToo bool) {
		is, ok := analyze(text)
		for _, m := range is {
			if !m.weak || weakToo {
				r.add(rel, line(e), m.msg)
			}
		}
		if !ok && weakToo {
			r.add(rel, line(e), "SQL text cannot be tokenized; refusing to pass")
		}
	}
	called := map[ast.Expr]bool{}
	ast.Inspect(f, func(n ast.Node) bool {
		if call, ok := n.(*ast.CallExpr); ok {
			called[call.Fun] = true
			if i, ok := r.sqlIndex(p, call); ok {
				r.sinkArg(p, call.Args[i], strong, done, report, func(e ast.Expr, m string) { r.add(rel, line(e), m) })
			}
		}
		e, ok := n.(ast.Expr)
		if !ok || done[e] {
			return true
		}
		if s, ok := isConstString(p, e); ok {
			report(e, s, strong[e])
			return false
		}
		if sel, ok := e.(*ast.SelectorExpr); ok {
			if fn, _ := p.Info.Uses[sel.Sel].(*types.Func); fn != nil && !called[sel] && (r.isDBSink(fn) || r.isWrapper(fn)) {
				r.add(rel, line(sel), "execution method used as a value (an alias hides its SQL argument; call it directly)")
			}
			if m := pgxMisuse(p, sel); m != "" {
				r.add(rel, line(sel), m)
			}
		}
		return true
	})
}

func (r *run) sinkArg(p *typedkit.Pkg, arg ast.Expr, strong, done map[ast.Expr]bool, report func(ast.Expr, string, bool), fail func(ast.Expr, string)) {
	o := r.origin(p, arg, 0)
	if s, ok := isConstString(p, o); ok {
		strong[arg] = true
		if o != arg {
			report(arg, s, true)
		}
		return
	}
	if id, ok := arg.(*ast.Ident); ok && r.params[p.Info.Uses[id]] {
		return
	}
	switch x := ast.Unparen(o).(type) {
	case *ast.CallExpr:
		if sel, ok := x.Fun.(*ast.SelectorExpr); ok && sel.Sel.Name == "Bind" {
			if id, ok := sel.X.(*ast.Ident); ok && strings.HasSuffix(p.PkgOf(id), sqlbPath) {
				return
			}
		}
	case *ast.BinaryExpr:
		if x.Op == gotoken.ADD {
			if text, ok := chainText(p, x, done); ok {
				report(arg, text, true)
				return
			}
		}
	}
	fail(arg, dynMsg)
}

// chainText joins a "+" chain into one text when every run-time operand is a value that cannot carry SQL structure (see safeValue) and
// the first operand is a constant that ends a word and starts with a plain DML/DDL verb. Any other run-time operand could contain a
// statement separator, so the chain is unprovable.
func chainText(p *typedkit.Pkg, x *ast.BinaryExpr, done map[ast.Expr]bool) (string, bool) {
	var parts []string
	bad := false
	var walk func(e ast.Expr)
	walk = func(e ast.Expr) {
		done[e] = true
		if b, ok := ast.Unparen(e).(*ast.BinaryExpr); ok && b.Op == gotoken.ADD {
			walk(b.X)
			walk(b.Y)
			return
		}
		if s, ok := isConstString(p, e); ok {
			parts = append(parts, s)
		} else if safeValue(p, e) {
			parts = append(parts, " x_dyn ")
		} else {
			bad = true
		}
	}
	walk(x)
	if bad {
		return "", false
	}
	head := parts[0]
	toks, _ := lex(head)
	if head == " x_dyn " || len(toks) == 0 || toks[0].kind != tWord || !safeHeads[toks[0].text] || isWordPart(head[len(head)-1]) {
		return "", false
	}
	return strings.Join(parts, ""), true
}

// safeValue: an integer formatted by strconv, a pgx.Identifier(...).Sanitize() quoted name, or a sqlb Builder.Arg placeholder ($n).
func safeValue(p *typedkit.Pkg, e ast.Expr) bool {
	call, ok := ast.Unparen(e).(*ast.CallExpr)
	if !ok {
		return false
	}
	sel, ok := call.Fun.(*ast.SelectorExpr)
	if !ok {
		return false
	}
	if id, ok := sel.X.(*ast.Ident); ok && p.PkgOf(id) == "strconv" {
		return sel.Sel.Name == "Itoa" || strings.HasPrefix(sel.Sel.Name, "Format")
	}
	fn, _ := p.Info.Uses[sel.Sel].(*types.Func)
	if fn == nil || fn.Pkg() == nil {
		return false
	}
	return sel.Sel.Name == "Sanitize" && strings.HasPrefix(fn.Pkg().Path(), pgxPrefix) ||
		sel.Sel.Name == "Arg" && strings.HasSuffix(fn.Pkg().Path(), sqlbPath)
}
