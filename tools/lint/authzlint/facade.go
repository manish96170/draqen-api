package main

import (
	"go/ast"
	"strings"

	"github.com/manish96170/draqen-api/tools/lint/lintkit"
)

// usesAuthz reports whether the file imports or names the authz package, which gates the facade rules so
// that unrelated Can/Require methods of other types are left alone.
func usesAuthz(f *ast.File, im lintkit.Imports) bool {
	for _, p := range im.Names {
		if strings.HasSuffix(p, authzPkg) {
			return true
		}
	}
	found := false
	ast.Inspect(f, func(n ast.Node) bool {
		if s, ok := n.(*ast.SelectorExpr); ok {
			if id, ok := s.X.(*ast.Ident); ok && id.Name == "authz" {
				found = true
			}
		}
		return !found
	})
	return found
}

func receiverIsAuthz(c *ast.CallExpr, gate bool) bool {
	if gate {
		return true
	}
	s := strings.ToLower(types(c.Fun.(*ast.SelectorExpr).X))
	return strings.Contains(s, "authz") || strings.Contains(s, "authoriz")
}

func types(e ast.Expr) string {
	switch x := e.(type) {
	case *ast.Ident:
		return x.Name
	case *ast.SelectorExpr:
		return types(x.X) + "." + x.Sel.Name
	}
	return ""
}

// constAtom accepts literals, constants and package-qualified names; a local variable or computed value fails.
func constAtom(e ast.Expr) bool {
	switch x := e.(type) {
	case *ast.BasicLit:
		return true
	case *ast.Ident:
		return x.Obj == nil || x.Obj.Kind == ast.Con
	case *ast.SelectorExpr:
		id, ok := x.X.(*ast.Ident)
		return ok && id.Obj == nil
	}
	return false
}

func isDecision(e ast.Expr, im lintkit.Imports) bool {
	s, ok := e.(*ast.SelectorExpr)
	if !ok || s.Sel.Name != "Decision" {
		return false
	}
	id, ok := s.X.(*ast.Ident)
	if !ok || id.Obj != nil {
		return false
	}
	p, imported := im.Names[id.Name]
	return strings.HasSuffix(p, authzPkg) || !imported && id.Name == "authz"
}

func isForge(x *ast.CompositeLit, im lintkit.Imports) bool {
	if !isDecision(x.Type, im) {
		return false
	}
	for i, el := range x.Elts {
		switch kv := el.(type) {
		case *ast.KeyValueExpr:
			if k, ok := kv.Key.(*ast.Ident); ok && k.Name == "Allow" && isTrue(kv.Value) {
				return true
			}
		default:
			if i == 0 && isTrue(el) {
				return true
			}
		}
	}
	return false
}

func isTrue(e ast.Expr) bool { id, ok := e.(*ast.Ident); return ok && id.Name == "true" }

func isPublic(f *ast.File) (found, reasoned bool) {
	for _, g := range f.Comments {
		for _, c := range g.List {
			if rest, ok := strings.CutPrefix(c.Text, "//authz:public"); ok {
				found = true
				reasoned = reasoned || (strings.HasPrefix(rest, " ") && strings.TrimSpace(rest) != "")
			}
		}
	}
	return
}
