package main

import (
	"go/ast"
	"go/token"
	"strings"
)

// cacheish reports whether x names a cache: a variable, field or selector element whose name contains "cache", or a value
// whose declared or constructed type name does.
func (c *ctx) cacheish(x ast.Expr) bool {
	switch e := ast.Unparen(x).(type) {
	case *ast.StarExpr:
		return c.cacheish(e.X)
	case *ast.IndexExpr:
		return c.cacheish(e.X)
	case *ast.SelectorExpr:
		return hasCache(e.Sel.Name) || c.cacheish(e.X)
	case *ast.Ident:
		if c.u.im.Pkg(e) != "" {
			return false
		}
		return hasCache(e.Name) || c.typedCache(e.Obj, e.Name)
	}
	return false
}

// cacheType reports a type or constructor expression that names a cache, by type name or by the path of its package.
func (c *ctx) cacheType(e ast.Expr) bool {
	if e == nil {
		return false
	}
	if hasCache(typeName(e)) {
		return true
	}
	found := false
	ast.Inspect(e, func(n ast.Node) bool {
		if s, ok := n.(*ast.SelectorExpr); ok {
			if id, ok := s.X.(*ast.Ident); ok {
				p := strings.ToLower(c.u.im.Pkg(id))
				found = found || strings.Contains(p, "cache") || strings.Contains(p, "lru") || strings.Contains(p, "ristretto")
			}
		}
		return !found
	})
	return found
}

func (c *ctx) typedCache(o *ast.Object, name string) bool {
	if o == nil {
		return false
	}
	switch d := o.Decl.(type) {
	case *ast.Field:
		return c.cacheType(d.Type)
	case *ast.ValueSpec:
		if c.cacheType(d.Type) {
			return true
		}
		for i, id := range d.Names {
			if id.Name == name && len(d.Values) == len(d.Names) {
				return c.cacheType(d.Values[i])
			}
		}
	case *ast.AssignStmt:
		for i, l := range d.Lhs {
			if id, ok := l.(*ast.Ident); ok && id.Name == name && len(d.Lhs) == len(d.Rhs) {
				return c.cacheType(d.Rhs[i])
			}
		}
	}
	return false
}

func (c *ctx) ctxLike(e ast.Expr) bool {
	id, ok := e.(*ast.Ident)
	if !ok {
		return false
	}
	if f, ok := idDecl(id).(*ast.Field); ok {
		return typeName(f.Type) == "Context"
	}
	return strings.HasSuffix(strings.ToLower(id.Name), "ctx") || id.Name == "context"
}

func idDecl(id *ast.Ident) any {
	if id.Obj == nil {
		return nil
	}
	return id.Obj.Decl
}

// nonString reports keys that are visibly not strings (struct, array, uuid or other qualified-type values); the rule is for string keys.
func (c *ctx) nonString(e ast.Expr) bool {
	switch x := ast.Unparen(e).(type) {
	case *ast.CompositeLit:
		return true
	case *ast.Ident:
		var t ast.Expr
		switch d := idDecl(x).(type) {
		case *ast.Field:
			t = d.Type
		case *ast.ValueSpec:
			t = d.Type
		}
		switch t.(type) {
		case *ast.SelectorExpr, *ast.ArrayType, *ast.StructType:
			return true
		}
		if as, ok := idDecl(x).(*ast.AssignStmt); ok && len(as.Lhs) == len(as.Rhs) {
			for i, l := range as.Lhs {
				if id, ok := l.(*ast.Ident); ok && id.Name == x.Name {
					_, lit := as.Rhs[i].(*ast.CompositeLit)
					return lit
				}
			}
		}
	}
	return false
}

func (c *ctx) obviousString(e ast.Expr) bool {
	switch x := ast.Unparen(e).(type) {
	case *ast.BasicLit:
		return x.Kind == token.STRING
	case *ast.BinaryExpr:
		return x.Op == token.ADD
	case *ast.CallExpr:
		_, n := c.u.im.Ref(x.Fun)
		return strings.HasPrefix(n, "Sprint")
	}
	return false
}
