package main

import (
	"go/ast"
	"go/token"
	"strings"

	"github.com/manish96170/draqen-api/tools/lint/lintkit"
)

func classify(v *pvar, im lintkit.Imports) (sentinel, static bool) {
	if len(v.spec.Values) != len(v.spec.Names) {
		return false, false
	}
	e := ast.Unparen(v.spec.Values[v.idx])
	if call, ok := e.(*ast.CallExpr); ok {
		pkgs, name := im.Ref(call.Fun)
		for _, p := range pkgs {
			if p == "errors" && name == "New" || p == "fmt" && name == "Errorf" || p == "regexp" && (name == "MustCompile" || name == "Compile") {
				return true, false
			}
		}
		return false, false
	}
	if u, ok := e.(*ast.UnaryExpr); ok && u.Op == token.AND {
		e = ast.Unparen(u.X)
	}
	lit, ok := e.(*ast.CompositeLit)
	if !ok {
		return false, false
	}
	if n := typeNameOf(lit.Type); strings.HasSuffix(n, "Error") && (strings.HasPrefix(v.name, "Err") || strings.HasPrefix(v.name, "err")) {
		return true, false
	}
	return false, len(lit.Elts) > 0 && isStatic(lit)
}

func typeNameOf(e ast.Expr) string {
	switch x := e.(type) {
	case *ast.Ident:
		return x.Name
	case *ast.SelectorExpr:
		return x.Sel.Name
	}
	return ""
}

// isStatic reports a literal built only of literals, constants and nested literals: a lookup table.
func isStatic(e ast.Expr) bool {
	switch x := ast.Unparen(e).(type) {
	case *ast.BasicLit, *ast.Ident, *ast.SelectorExpr, *ast.ArrayType, *ast.MapType:
		return true
	case *ast.UnaryExpr:
		return isStatic(x.X)
	case *ast.BinaryExpr:
		return isStatic(x.X) && isStatic(x.Y)
	case *ast.KeyValueExpr:
		return isStatic(x.Key) && isStatic(x.Value)
	case *ast.CompositeLit:
		for _, el := range x.Elts {
			if !isStatic(el) {
				return false
			}
		}
		return true
	}
	return false
}

// varEvidence says why a package-level variable can hold request or tenant data, or "".
func varEvidence(v *pvar) string {
	im := v.u.im
	if wordsHit(v.name) {
		return "its name is tenant-capable"
	}
	if v.spec.Type != nil && typeEvidence(v.spec.Type, im) {
		return "its type is tenant-capable"
	}
	if len(v.spec.Values) != len(v.spec.Names) {
		return ""
	}
	why := ""
	ast.Inspect(v.spec.Values[v.idx], func(n ast.Node) bool {
		switch x := n.(type) {
		case *ast.CompositeLit:
			if x.Type != nil && typeEvidence(x.Type, im) {
				why = "its type is tenant-capable"
			}
		case *ast.CallExpr:
			if id, ok := x.Fun.(*ast.Ident); ok && (id.Name == "make" || id.Name == "new") && id.Obj == nil && len(x.Args) > 0 && typeEvidence(x.Args[0], im) {
				why = "its type is tenant-capable"
			}
		}
		return why == ""
	})
	return why
}

func varFindings(pkgs map[string]*pkgInfo) []finding {
	var out []finding
	for _, p := range pkgs {
		for _, v := range p.vars {
			if v.sentinel || v.static && !v.written {
				continue
			}
			if why := varEvidence(v); why != "" {
				out = append(out, finding{v.u.rel, v.line, "pkg-var-tenant", "package-level variable " + v.name + ": " + why + "; keep tenant data in RequestContext or a tenantcache"})
			}
		}
	}
	return out
}
