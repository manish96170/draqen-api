package main

import (
	"go/ast"
	"path/filepath"
	"strings"

	"github.com/manish96170/draqen-api/tools/lint/lintkit"
)

const authzPkg = "/internal/platform/authz"

// arity is the argument count of each facade method; the atom is always argument 2.
var arity = map[string]int{"Can": 4, "Require": 5, "Plan": 3, "Explain": 4}

func facadeCall(e ast.Expr) (string, *ast.CallExpr) {
	c, ok := e.(*ast.CallExpr)
	if !ok {
		return "", nil
	}
	sel, ok := c.Fun.(*ast.SelectorExpr)
	if !ok {
		return "", nil
	}
	if n, known := arity[sel.Sel.Name]; !known || n != len(c.Args) {
		return "", nil
	}
	return sel.Sel.Name, c
}

func checkFile(root, rel string) ([]finding, error) {
	fset, file, err := lintkit.Parse(root, rel)
	if err != nil {
		return nil, err
	}
	im := lintkit.ImportsOf(file)
	gate := usesAuthz(file, im)
	var out []finding
	add := func(n ast.Node, rule, msg string) {
		out = append(out, finding{rel, rule, msg, fset.Position(n.Pos()).Line, lintkit.FuncAt(file, n.Pos())})
	}
	dropped, checks := map[*ast.CallExpr]bool{}, 0
	testkit := strings.HasPrefix(rel, "internal/platform/testkit/")
	ast.Inspect(file, func(n ast.Node) bool {
		switch x := n.(type) {
		case *ast.CompositeLit:
			if !testkit && isForge(x, im) {
				add(x, "decision-forge", "authz.Decision{Allow: true} built outside the authz engine")
			}
		case *ast.ExprStmt:
			if name, c := facadeCall(x.X); name == "Require" && receiverIsAuthz(c, gate) {
				dropped[c] = true
				add(c, "result-dropped", "Require error is dropped")
			}
		case *ast.AssignStmt:
			checkAssign(x, gate, dropped, add)
		}
		return true
	})
	ast.Inspect(file, func(n ast.Node) bool {
		e, ok := n.(ast.Expr)
		if !ok {
			return true
		}
		name, c := facadeCall(e)
		if name == "" || !receiverIsAuthz(c, gate) {
			return true
		}
		if !constAtom(c.Args[2]) {
			add(c.Args[2], "atom-const", name+" atom must be a constant, not a computed value")
		}
		return true
	})
	ast.Inspect(file, func(n ast.Node) bool {
		if e, ok := n.(ast.Expr); ok {
			if name, c := facadeCall(e); (name == "Require" || name == "Can") && !dropped[c] {
				checks++
			}
		}
		return true
	})
	if strings.HasPrefix(filepath.Base(rel), "handler_") {
		out = append(out, handlerRule(rel, file, checks)...)
	}
	return out, nil
}

func checkAssign(x *ast.AssignStmt, gate bool, dropped map[*ast.CallExpr]bool, add func(ast.Node, string, string)) {
	if len(x.Rhs) != 1 {
		return
	}
	name, c := facadeCall(x.Rhs[0])
	if c == nil || !receiverIsAuthz(c, gate) {
		return
	}
	blank := func(e ast.Expr) bool { id, ok := e.(*ast.Ident); return ok && id.Name == "_" }
	switch {
	case name == "Can" && blank(x.Lhs[0]):
		dropped[c] = true
		add(c, "result-dropped", "Can Decision is discarded")
	case name == "Require" && blank(x.Lhs[0]):
		dropped[c] = true
		add(c, "result-dropped", "Require error is dropped")
	}
}

func handlerRule(rel string, f *ast.File, checks int) []finding {
	public, reasoned := isPublic(f)
	switch {
	case public && !reasoned:
		return []finding{{rel, "handler-no-authz", "//authz:public needs a reason", 1, "-"}}
	case checks == 0 && !public:
		return []finding{{rel, "handler-no-authz", "handler file has no authz.Require, authz.Can or //authz:public <reason> (F00 2.2 router)", 1, "-"}}
	}
	return nil
}
