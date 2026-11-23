package main

import (
	"go/ast"
	"go/token"
	"strconv"
	"strings"

	"github.com/manish96170/draqen-api/tools/lint/lintkit"
)

type use struct {
	file, key string
	line      int
}

func flagCall(e ast.Node) (*ast.CallExpr, string) {
	c, ok := e.(*ast.CallExpr)
	if !ok {
		return nil, ""
	}
	sel, ok := c.Fun.(*ast.SelectorExpr)
	if !ok || (sel.Sel.Name != "Enabled" || len(c.Args) != 2) && (sel.Sel.Name != "Variant" || len(c.Args) != 3) {
		return nil, ""
	}
	if !flagReceiver(sel.X) {
		return nil, ""
	}
	return c, sel.Sel.Name
}

// flagReceiver accepts a receiver named like a flag service or declared with a flags.* type.
func flagReceiver(e ast.Expr) bool {
	if strings.Contains(strings.ToLower(recv(e)), "flag") {
		return true
	}
	id, ok := e.(*ast.Ident)
	if !ok || id.Obj == nil {
		return false
	}
	f, ok := id.Obj.Decl.(*ast.Field)
	if !ok {
		return false
	}
	t, ok := f.Type.(*ast.SelectorExpr)
	if !ok {
		return false
	}
	x, ok := t.X.(*ast.Ident)
	return ok && x.Name == "flags"
}

func recv(e ast.Expr) string {
	switch x := e.(type) {
	case *ast.Ident:
		return x.Name
	case *ast.SelectorExpr:
		return recv(x.X) + "." + x.Sel.Name
	}
	return ""
}

func resolveKey(e ast.Expr, consts map[string]string) (string, bool) {
	switch k := e.(type) {
	case *ast.BasicLit:
		s, err := strconv.Unquote(k.Value)
		return s, k.Kind == token.STRING && err == nil
	case *ast.Ident:
		if k.Obj != nil && k.Obj.Kind != ast.Con {
			return "", false
		}
		s := consts[k.Name]
		return s, s != ""
	case *ast.SelectorExpr:
		if id, ok := k.X.(*ast.Ident); ok && id.Obj == nil {
			s := consts[k.Sel.Name]
			return s, s != ""
		}
	}
	return "", false
}

func scanGo(root, rel string, consts map[string]string) (uses []use, out []finding, err error) {
	fset, file, err := lintkit.Parse(root, rel)
	if err != nil {
		return nil, nil, err
	}
	ast.Inspect(file, func(n ast.Node) bool {
		if c, name := flagCall(n); c != nil {
			line := fset.Position(c.Pos()).Line
			if key, ok := resolveKey(c.Args[1], consts); ok {
				uses = append(uses, use{rel, key, line})
			} else {
				out = append(out, finding{rel, "flag-key-nonconst", name + " key must be a constant", line})
			}
		}
		if s, ok := n.(*ast.IfStmt); ok && condHasFlag(s.Cond) && guardsSecurity(s) {
			out = append(out, finding{rel, "flag-gates-security", "a feature flag guards an authz or entitlement call (RULE-30)", fset.Position(s.Pos()).Line})
		}
		return true
	})
	return uses, out, nil
}

func condHasFlag(e ast.Expr) bool {
	found := false
	ast.Inspect(e, func(n ast.Node) bool {
		if c, _ := flagCall(n); c != nil {
			found = true
		}
		return !found
	})
	return found
}

var securityCalls = map[string]int{"Require": 5, "Can": 4, "Plan": 3, "Explain": 4, "Has": 3, "Check": 3, "CheckLimit": 5}

func guardsSecurity(s *ast.IfStmt) bool {
	found := false
	ast.Inspect(s, func(n ast.Node) bool {
		if c, ok := n.(*ast.CallExpr); ok {
			if sel, ok := c.Fun.(*ast.SelectorExpr); ok && securityCalls[sel.Sel.Name] == len(c.Args) {
				r := strings.ToLower(recv(sel.X))
				found = found || sel.Sel.Name == "Require" || sel.Sel.Name == "Can" ||
					strings.Contains(r, "authz") || strings.Contains(r, "auth") || strings.Contains(r, "entitle")
			}
		}
		return true
	})
	return found
}
