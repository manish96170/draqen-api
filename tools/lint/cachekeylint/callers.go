package main

import (
	"fmt"
	"go/ast"
	"go/token"
)

func (c *ctx) paramOK(o *ast.Object, at token.Pos) bool {
	if p, ok := c.guarded[o]; ok && p < at {
		return true
	}
	if c.fd == nil || ast.IsExported(c.fd.Name.Name) {
		return false
	}
	if c.fd.Recv != nil && hasCache(recvName(c.fd)) {
		return true
	}
	return c.callersPass(o)
}

// callersPass accepts a parameter of an unexported function when every call in the package passes a tenantcache key for it.
func (c *ctx) callersPass(o *ast.Object) bool {
	idx, name := -1, c.fd.Name.Name
	i := 0
	for _, f := range c.fd.Type.Params.List {
		for _, n := range f.Names {
			if n.Obj == o {
				idx = i
			}
			i++
		}
	}
	key := fmt.Sprint(name, "#", idx)
	if idx < 0 || c.p.busy[key] || len(c.p.sites[name]) == 0 {
		return false
	}
	c.p.busy[key] = true
	defer delete(c.p.busy, key)
	for _, s := range c.p.sites[name] {
		if idx >= len(s.call.Args) || s.c.why(s.call.Args[idx], s.call.Pos(), map[*ast.Object]bool{}) != "" {
			return false
		}
	}
	return true
}
