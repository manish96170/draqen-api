package main

import (
	"go/ast"
	"go/token"
	"strings"

	"github.com/manish96170/draqen-api/tools/lint/lintkit"
)

// unit is one parsed non-test file; pkgInfo groups the files of a directory and holds the function summaries.
type unit struct {
	rel  string
	fset *token.FileSet
	file *ast.File
	im   lintkit.Imports
}

type pkgInfo struct {
	files []*unit
	good  map[string]bool // function or method name -> every return is a tenantcache key
	sites map[string][]site
	busy  map[string]bool
}

// site is one call of a package function or method (by name) with the context of its caller.
type site struct {
	c    *ctx
	call *ast.CallExpr
}

// ctx is the key-flow context of one declaration: what each local object is assigned, which parameters are guarded.
type ctx struct {
	u           *unit
	p           *pkgInfo
	fd          *ast.FuncDecl
	assigns     map[*ast.Object][]ast.Expr
	bad         map[*ast.Object]string
	rangeOK     map[*ast.Object]bool
	guarded     map[*ast.Object]token.Pos
	methodAlias map[*ast.Object]ast.Expr
}

func isTC(path string) bool { return path == "tenantcache" || strings.HasSuffix(path, "/tenantcache") }

// tcCall reports the tenantcache function a call names (Key, MustKey, Guard, IsErrorKey), resolving alias and dot imports.
func (c *ctx) tcCall(e ast.Expr) (string, *ast.CallExpr) {
	call, ok := ast.Unparen(e).(*ast.CallExpr)
	if !ok {
		return "", nil
	}
	pkgs, name := c.u.im.Ref(call.Fun)
	for _, p := range pkgs {
		if isTC(p) {
			return name, call
		}
	}
	return "", call
}

func (c *ctx) isNilWorkspace(e ast.Expr) bool {
	pkgs, name := c.u.im.Ref(ast.Unparen(e))
	for _, p := range pkgs {
		if p == "github.com/google/uuid" && name == "Nil" {
			return true
		}
	}
	return false
}

// why returns "" when e is a key built by tenantcache.Key or MustKey on every path, else the reason it is not.
func (c *ctx) why(e ast.Expr, at token.Pos, seen map[*ast.Object]bool) string {
	e = ast.Unparen(e)
	switch x := e.(type) {
	case *ast.BasicLit:
		return "literal key"
	case *ast.BinaryExpr:
		return "key built by concatenation"
	case *ast.CallExpr:
		return c.whyCall(x, at, seen)
	case *ast.Ident:
		return c.whyIdent(x, at, seen)
	}
	return "key not built by tenantcache.Key or MustKey"
}

func (c *ctx) whyCall(x *ast.CallExpr, at token.Pos, seen map[*ast.Object]bool) string {
	if name, call := c.tcCall(x); name == "Key" || name == "MustKey" {
		if len(call.Args) >= 1 && c.isNilWorkspace(call.Args[0]) {
			return "error key: nil workspace"
		}
		if len(call.Args) >= 2 {
			if l, ok := ast.Unparen(call.Args[1]).(*ast.BasicLit); ok && (l.Value == `""` || l.Value == "``") {
				return "error key: empty kind"
			}
		}
		return ""
	}
	switch f := ast.Unparen(x.Fun).(type) {
	case *ast.Ident:
		if f.Name == "string" && f.Obj == nil && len(x.Args) == 1 {
			return c.why(x.Args[0], at, seen)
		}
		if (f.Obj == nil || f.Obj.Kind == ast.Fun) && c.p.good[f.Name] {
			return ""
		}
	case *ast.SelectorExpr:
		if id, ok := f.X.(*ast.Ident); ok && c.u.im.Pkg(id) == "" && c.p.good[f.Sel.Name] {
			return ""
		}
	}
	return "key built by a call that is not tenantcache.Key or MustKey (fmt.Sprintf, helper)"
}

func (c *ctx) whyIdent(x *ast.Ident, at token.Pos, seen map[*ast.Object]bool) string {
	o := x.Obj
	switch {
	case o == nil:
		return "key of unknown origin"
	case o.Kind == ast.Con:
		return "constant key"
	case c.bad[o] != "":
		return "key variable is " + c.bad[o]
	case c.rangeOK[o]:
		return ""
	}
	if _, isParam := o.Decl.(*ast.Field); isParam {
		if len(c.assigns[o]) == 0 && c.paramOK(o, at) {
			return ""
		}
		return "key parameter is not refused through tenantcache.Guard"
	}
	if seen[o] || len(c.assigns[o]) == 0 {
		return "key of unknown origin"
	}
	seen[o] = true
	defer delete(seen, o)
	for _, r := range c.assigns[o] {
		if w := c.why(r, at, seen); w != "" {
			return "key variable holds: " + w
		}
	}
	return ""
}
