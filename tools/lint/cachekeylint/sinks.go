package main

import (
	"go/ast"
	"strings"
)

// keyed are the cache methods whose first non-context argument is a key (compared case-insensitively).
var keyed = map[string]bool{"get": true, "set": true, "put": true, "delete": true, "load": true, "store": true, "add": true, "remove": true,
	"peek": true, "has": true, "contains": true, "del": true, "getorset": true, "loadorstore": true, "loadanddelete": true, "swap": true,
	"compareandswap": true, "incr": true, "decr": true, "expire": true, "touch": true, "invalidate": true, "lookup": true, "fetch": true,
	"resolve": true, "evict": true, "forget": true, "refresh": true, "getif": true, "setex": true, "setnx": true, "getset": true}

// sinks returns the (call node, key expression) pairs of every cache access inside root.
func (c *ctx) sinks(root ast.Node) (calls []ast.Node, keys []ast.Expr) {
	add := func(n ast.Node, k ast.Expr) { calls, keys = append(calls, n), append(keys, k) }
	ast.Inspect(root, func(n ast.Node) bool {
		switch x := n.(type) {
		case *ast.IndexExpr:
			if c.cacheish(x.X) {
				add(x, x.Index)
			}
		case *ast.CallExpr:
			c.callSink(x, add)
		case *ast.ValueSpec:
			for i, id := range x.Names {
				if len(x.Values) == len(x.Names) {
					c.seedSink(id, x.Values[i], add)
				}
			}
		case *ast.AssignStmt:
			for i, l := range x.Lhs {
				if id, ok := l.(*ast.Ident); ok && len(x.Lhs) == len(x.Rhs) {
					c.seedSink(id, x.Rhs[i], add)
				}
			}
		}
		return true
	})
	return
}

// seedSink treats the keys of a map literal assigned to a cache as keys written to it.
func (c *ctx) seedSink(id *ast.Ident, v ast.Expr, add func(ast.Node, ast.Expr)) {
	if u, ok := ast.Unparen(v).(*ast.UnaryExpr); ok {
		v = u.X
	}
	lit, ok := ast.Unparen(v).(*ast.CompositeLit)
	if !ok || lit.Type == nil || !c.cacheish(id) {
		return
	}
	if _, isMap := lit.Type.(*ast.MapType); !isMap {
		return
	}
	for _, el := range lit.Elts {
		if kv, ok := el.(*ast.KeyValueExpr); ok {
			add(kv, kv.Key)
		}
	}
}

func (c *ctx) callSink(x *ast.CallExpr, add func(ast.Node, ast.Expr)) {
	switch f := ast.Unparen(x.Fun).(type) {
	case *ast.Ident:
		switch {
		case f.Name == "delete" && f.Obj == nil && len(x.Args) == 2 && c.cacheish(x.Args[0]):
			add(x, x.Args[1])
		case c.methodAlias[f.Obj] != nil && f.Obj != nil:
			c.argSink(x, add)
		case hasCache(f.Name):
			c.looseSink(x, add)
		}
	case *ast.SelectorExpr:
		switch {
		case !c.cacheish(f.X) && hasCache(f.Sel.Name):
			c.looseSink(x, add)
		case !c.cacheish(f.X):
		case keyed[strings.ToLower(f.Sel.Name)]:
			c.argSink(x, add)
		default:
			c.looseSink(x, add)
		}
	}
}

// argSink checks the first argument that is not a context.
func (c *ctx) argSink(x *ast.CallExpr, add func(ast.Node, ast.Expr)) {
	i := 0
	if len(x.Args) > 0 && c.ctxLike(x.Args[0]) {
		i = 1
	}
	if i < len(x.Args) {
		add(x, x.Args[i])
	}
}

// looseSink checks only the arguments that are visibly raw keys (string literal, concatenation, Sprintf, constant) of a call
// whose key position is unknown.
func (c *ctx) looseSink(x *ast.CallExpr, add func(ast.Node, ast.Expr)) {
	for _, a := range x.Args {
		if id, ok := a.(*ast.Ident); c.obviousString(a) || ok && id.Obj != nil && id.Obj.Kind == ast.Con {
			add(x, a)
		}
	}
}
