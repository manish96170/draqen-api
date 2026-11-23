package main

import (
	"go/types"
	"strings"
)

var readVerbs = set("get", "load", "peek", "getif", "getorset", "loadorstore", "getset")
var writeVerbs = set("set", "put", "store", "setex", "setnx", "swap", "touch", "getorset", "loadorstore", "getset")
var otherVerbs = set("delete", "del", "remove", "evict", "forget", "invalidate", "loadanddelete", "compareandswap", "compareanddelete")

func set(names ...string) map[string]bool {
	m := map[string]bool{}
	for _, n := range names {
		m[n] = true
	}
	return m
}

// shaped reports whether t is a cache by its method set: a module type with a write verb that takes a string (or any) key. A type that only reads is a lookup. The name of the
// type, field or variable does not matter, and promoted methods, generic and interface types count.
func (w *world) shaped(t types.Type) bool {
	if t == nil {
		return false
	}
	if v, ok := w.shape[t]; ok {
		return v
	}
	base := t
	if p, ok := t.(*types.Pointer); ok {
		base = p.Elem()
	}
	if !w.local(base) || types.IsInterface(base) {
		w.shape[t] = false
		return false
	}
	if !types.IsInterface(base) {
		base = types.NewPointer(base)
	}
	ms := types.NewMethodSet(base)
	var wr bool
	for i := 0; i < ms.Len(); i++ {
		fn, ok := ms.At(i).Obj().(*types.Func)
		if !ok {
			continue
		}
		i, keyed := keyedParam(fn)
		if !keyed || !keyType(fn.Type().(*types.Signature).Params().At(i).Type()) {
			continue
		}
		n := strings.ToLower(fn.Name())
		wr = wr || writeVerbs[n]
	}
	w.shape[t] = wr
	return wr
}

// keyedParam returns the index of the key parameter of a cache method: the first parameter that is not a context, for a verb of
// the cache vocabulary. Other methods of the type are not cache accesses.
func keyedParam(fn *types.Func) (int, bool) {
	sig, ok := fn.Type().(*types.Signature)
	if !ok {
		return 0, false
	}
	i := 0
	if sig.Params().Len() > 0 && isContext(sig.Params().At(0).Type()) {
		i = 1
	}
	if i >= sig.Params().Len() {
		return 0, false
	}
	n := strings.ToLower(fn.Name())
	return i, readVerbs[n] || writeVerbs[n] || otherVerbs[n]
}

func isContext(t types.Type) bool {
	n, ok := t.(*types.Named)
	return ok && n.Obj().Pkg() != nil && n.Obj().Pkg().Path() == "context" && n.Obj().Name() == "Context"
}

func isStr(t types.Type) bool {
	b, ok := t.Underlying().(*types.Basic)
	return ok && b.Info()&types.IsString != 0
}

// local reports a named type declared in the module, or sync.Map: the types whose key discipline this lint can judge.
func (w *world) local(t types.Type) bool {
	n, ok := t.(*types.Named)
	if !ok || n.Obj().Pkg() == nil {
		return false
	}
	p := n.Obj().Pkg().Path()
	return strings.HasPrefix(p, w.mod+"/") || p == "sync" && n.Obj().Name() == "Map"
}

// keyType accepts the key parameter types of a cache verb: a string, or an interface (sync.Map).
func keyType(t types.Type) bool { return isStr(t) || types.IsInterface(t) }
