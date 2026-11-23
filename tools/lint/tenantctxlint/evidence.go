package main

import (
	"go/types"
	"strings"
)

var tenantPkgTypes = map[string]map[string]bool{"context": {"Context": true}, "net/http": {"Request": true, "ResponseWriter": true,
	"Header": true, "Cookie": true}, "sync": {"Pool": true, "Map": true}, "sync/atomic": {"Value": true}, "github.com/google/uuid": {"UUID": true}}

// tenantCapable reports whether a value of type t can hold request or tenant data: request, tenant and identity types, sync pools
// and maps, and untyped any values, found through pointers, containers and struct fields.
func (w *world) tenantCapable(t types.Type) bool { return w.capable(t, map[types.Type]bool{}, 0) }

func (w *world) capable(t types.Type, seen map[types.Type]bool, depth int) bool {
	if t == nil || depth > 6 || seen[t] {
		return false
	}
	seen[t] = true
	switch x := t.(type) {
	case *types.Named:
		if o := x.Obj(); o.Pkg() != nil {
			p := o.Pkg().Path()
			if tenantPkgTypes[p][o.Name()] || p == w.mod+"/internal/platform/reqctx" || p == w.mod+"/internal/platform/tenancy" {
				return true
			}
		}
		return w.capable(x.Underlying(), seen, depth+1)
	case *types.Pointer:
		return w.capable(x.Elem(), seen, depth+1)
	case *types.Slice:
		return w.capable(x.Elem(), seen, depth+1)
	case *types.Array:
		return w.capable(x.Elem(), seen, depth+1)
	case *types.Chan:
		return w.capable(x.Elem(), seen, depth+1)
	case *types.Map:
		return w.capable(x.Key(), seen, depth+1) || w.capable(x.Elem(), seen, depth+1)
	case *types.Interface:
		return x.NumMethods() == 0
	case *types.Struct:
		for i := 0; i < x.NumFields(); i++ {
			if w.capable(x.Field(i).Type(), seen, depth+1) {
				return true
			}
		}
	}
	return false
}

// immutable reports a value that nothing can change meaningfully: an error value or a compiled regular expression.
func immutable(t types.Type) bool {
	if t == nil {
		return false
	}
	if types.Implements(t, errorType) || types.Implements(types.NewPointer(t), errorType) {
		return true
	}
	p, ok := t.(*types.Pointer)
	if !ok {
		return false
	}
	n, ok := p.Elem().(*types.Named)
	return ok && n.Obj().Pkg() != nil && n.Obj().Pkg().Path() == "regexp" && strings.HasPrefix(n.Obj().Name(), "Regexp")
}

var errorType = types.Universe.Lookup("error").Type().Underlying().(*types.Interface)
