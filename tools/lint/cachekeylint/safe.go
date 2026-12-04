package main

import (
	"go/ast"
	"go/types"
)

type verdict struct{ rule, msg string }

func (v verdict) ok() bool { return v.rule == "" }

var notKey = verdict{"key-not-tenantcache", "key not built by tenantcache.Key or MustKey"}

// safe says whether e may reach a cache access at a point where the refusals st hold.
func (w *world) safe(e ast.Expr, st refset, k kctx, seen map[types.Object]bool) verdict {
	e = ast.Unparen(e)
	if tv, ok := k.p.Info.Types[e]; ok && tv.Value != nil {
		return verdict{"key-not-tenantcache", "constant key"}
	}
	switch x := e.(type) {
	case *ast.CallExpr:
		return w.safeCall(x, st, k, seen)
	case *ast.Ident:
		return w.safeIdent(x, st, k, seen)
	case *ast.BinaryExpr:
		return verdict{"key-not-tenantcache", "key built by concatenation"}
	}
	return notKey
}

func (w *world) safeCall(x *ast.CallExpr, st refset, k kctx, seen map[types.Object]bool) verdict {
	if tv, ok := k.p.Info.Types[x.Fun]; ok && tv.IsType() && len(x.Args) == 1 {
		return w.safe(x.Args[0], st, k, seen)
	}
	switch k.p.CacheMember(k.f, x.Fun) {
	case "MustKey":
		return verdict{}
	case "Key":
		if len(x.Args) >= 1 && isNilWS(k, x.Args[0]) {
			return verdict{"error-key", "error key: nil workspace"}
		}
		if len(x.Args) >= 2 {
			if tv := k.p.Info.Types[x.Args[1]]; tv.Value != nil && tv.Value.String() == `""` {
				return verdict{"error-key", "error key: empty kind"}
			}
		}
		return verdict{"key-unrefused", "tenantcache.Key can return an error key; keep it in a variable and refuse it through tenantcache.Guard before the access"}
	}
	if fn, _ := callee(k.p.Info, x.Fun); fn != nil && w.retProv(fn.Origin(), map[*types.Func]bool{}) {
		return verdict{"key-unrefused", "key from a helper must be refused through tenantcache.Guard before the access"}
	}
	return verdict{"key-not-tenantcache", "key built by a call that is not tenantcache.Key or MustKey (fmt.Sprintf, helper)"}
}

func isNilWS(k kctx, e ast.Expr) bool {
	s, ok := ast.Unparen(e).(*ast.SelectorExpr)
	if !ok || s.Sel.Name != "Nil" {
		return false
	}
	id, ok := s.X.(*ast.Ident)
	return ok && k.p.PkgOf(id) == "github.com/google/uuid"
}

func (w *world) safeIdent(x *ast.Ident, st refset, k kctx, seen map[types.Object]bool) verdict {
	o := objOf(k, x)
	if o == nil || seen[o] {
		return notKey
	}
	seen[o] = true
	defer delete(seen, o)
	if v, ok := st[o]; ok && !v {
		return verdict{"error-key", "cache access in the branch where the key is an error key"}
	}
	if r, ok := w.rkey[o]; ok {
		if w.rootVar(r.e, r.k, 0) != nil {
			return verdict{}
		}
		return verdict{"key-not-tenantcache", "key is a range variable of something that is not a cache"}
	}
	ref := w.params[o]
	if pr, isParam := w.params[o]; isParam && pr.fn != nil {
		return w.safeParam(o, st[o], ref, seen)
	}
	as := w.assigns[o]
	if w.bad[o] || len(as) == 0 {
		return verdict{"key-not-tenantcache", "key variable is not assigned a tenantcache key"}
	}
	for _, a := range as {
		if st[o] && w.prov(a.e, a.k, map[types.Object]bool{o: true}) {
			continue
		}
		if v := w.safe(a.e, refset{}, a.k, seen); !v.ok() {
			if st[o] {
				return verdict{"key-not-tenantcache", "key variable holds a value not built by tenantcache.Key or MustKey"}
			}
			return v
		}
	}
	return verdict{}
}

// safeParam accepts a parameter that is refused in the function and passed a tenantcache key by every caller, or that every caller
// passes already safe. A function with no static caller, used as a value or reachable through an interface proves nothing.
func (w *world) safeParam(o types.Object, refused bool, pr paramRef, seen map[types.Object]bool) verdict {
	if !w.callersKnown(pr.fn) {
		return verdict{"key-origin", "key parameter of a function whose callers cannot all be seen (exported, unused, method value or interface)"}
	}
	for _, s := range w.sites[pr.fn] {
		if pr.idx >= len(s.call.Args) || s.call.Ellipsis.IsValid() {
			return verdict{"key-origin", "key parameter passed through a spread or multi-value call"}
		}
		a := s.call.Args[pr.idx]
		if refused && w.prov(a, s.k, map[types.Object]bool{o: true}) {
			continue
		}
		if v := w.safe(a, s.st, s.k, seen); !v.ok() {
			return verdict{"key-origin", "a caller passes a key that is not a tenantcache key: " + v.msg}
		}
	}
	return verdict{}
}

func (w *world) callersKnown(fn *types.Func) bool {
	return len(w.sites[fn]) > 0 && !w.escaped[fn] && (fn.Type().(*types.Signature).Recv() == nil || !w.iface[fn.Name()])
}
