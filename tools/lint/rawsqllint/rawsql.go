package main

import (
	"go/ast"
	"go/token"
	"strconv"
	"strings"

	"github.com/manish96170/draqen-api/tools/lint/lintkit"
)

// fold evaluates a string constant built from literals and +.
func fold(e ast.Expr) (string, bool) {
	switch x := e.(type) {
	case *ast.BasicLit:
		s, err := strconv.Unquote(x.Value)
		return s, x.Kind == token.STRING && err == nil
	case *ast.ParenExpr:
		return fold(x.X)
	case *ast.BinaryExpr:
		l, ok1 := fold(x.X)
		r, ok2 := fold(x.Y)
		return l + r, x.Op == token.ADD && ok1 && ok2
	}
	return "", false
}

func isSQL(s string) bool { return sqlLike.MatchString(s) || guc.MatchString(s) }

// literals joins every string literal inside e.
func literals(e ast.Expr) string {
	var sb strings.Builder
	ast.Inspect(e, func(n ast.Node) bool {
		if l, ok := n.(*ast.BasicLit); ok && l.Kind == token.STRING {
			s, _ := strconv.Unquote(l.Value)
			sb.WriteString(s + " ")
		}
		return true
	})
	return sb.String()
}

// rawArg reports whether e builds SQL text inline: a literal, concatenation or fmt.Sprintf whose literal
// parts look like SQL, or a local variable declared from such an expression.
func rawArg(e ast.Expr, im lintkit.Imports, depth int) bool {
	switch x := e.(type) {
	case *ast.ParenExpr:
		return rawArg(x.X, im, depth)
	case *ast.BasicLit, *ast.BinaryExpr:
		if b, ok := x.(*ast.BinaryExpr); ok && b.Op != token.ADD {
			return false
		}
		return isSQL(literals(x.(ast.Expr)))
	case *ast.CallExpr:
		pkgs, name := im.Ref(x.Fun)
		return name == "Sprintf" && len(pkgs) == 1 && pkgs[0] == "fmt" && isSQL(literals(x))
	case *ast.Ident:
		return depth < 4 && x.Obj != nil && declaredRaw(x, im, depth+1)
	}
	return false
}

func declaredRaw(id *ast.Ident, im lintkit.Imports, depth int) bool {
	switch d := id.Obj.Decl.(type) {
	case *ast.AssignStmt:
		for i, l := range d.Lhs {
			if li, ok := l.(*ast.Ident); ok && li.Name == id.Name && len(d.Rhs) == len(d.Lhs) {
				return rawArg(d.Rhs[i], im, depth)
			}
		}
	case *ast.ValueSpec:
		for i, n := range d.Names {
			if n.Name == id.Name && i < len(d.Values) {
				return rawArg(d.Values[i], im, depth)
			}
		}
	}
	return false
}
