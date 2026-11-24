package typedkit

import (
	"go/ast"
	"go/types"
	"strings"
)

// Startup answers which functions provably run only while the process starts: init functions, main of a command, and functions
// whose every call is a direct call from such a function. A call inside a closure, a go statement, a function used as a value or a
// method reached through an interface proves nothing, so none of them makes its callee startup code.
type Startup struct {
	ok map[*types.Func]bool
}

type callEdge struct {
	from *types.Func // nil when the call is not directly in a function body (closure, package variable initializer)
	live bool        // false for closure and go statement calls
}

// ReviewedStartup lists functions that are documented as run-from-init only and have no caller in the module yet, so the call graph
// cannot prove it. It is the one narrow, explicit exception to the startup proof and needs owner approval (module-relative path
// and function name). Remove a row as soon as a real init caller exists.
var ReviewedStartup = map[string]Reviewed{
	"internal/platform/apperr.RegisterConstraint": {"doc: call it from package init; no caller until the adapters register their constraints", "F00", "2027-03-31"},
	"internal/platform/obs.Configure":             {"doc: call once at boot; no caller until the bootstrap main exists", "F00", "2027-03-31"},
	"internal/platform/obs.SetTracerProvider":     {"bootstrap installs the provider; no caller until the bootstrap main exists", "F00", "2027-03-31"},
	"internal/platform/events.Configure":          {"doc: boot-time wiring; no caller until the bootstrap main exists", "F00", "2027-03-31"},
}

// Reviewed is one ReviewedStartup row: why it is accepted, who owns burning it down, and the last day (YYYY-MM-DD) it may stay.
type Reviewed struct{ Reason, Owner, Expires string }

// Funcs lists the declared functions of the world with their packages.
func (w *World) Funcs() map[*types.Func]*Pkg {
	out := map[*types.Func]*Pkg{}
	for _, p := range w.Pkgs {
		for _, f := range p.Files {
			for _, d := range f.Decls {
				if fd, ok := d.(*ast.FuncDecl); ok {
					if fn, ok := p.Info.Defs[fd.Name].(*types.Func); ok {
						out[fn] = p
					}
				}
			}
		}
	}
	return out
}

// ComputeStartup builds the startup set of the world.
func ComputeStartup(w *World) *Startup {
	callers := map[*types.Func][]callEdge{}
	loose := map[*types.Func]bool{}
	iface := map[string]bool{}
	roots := map[*types.Func]bool{}
	for _, p := range w.Pkgs {
		for _, f := range p.Files {
			for _, d := range f.Decls {
				fd, ok := d.(*ast.FuncDecl)
				if !ok {
					if gd, ok := d.(*ast.GenDecl); ok {
						collect(p, gd, nil, false, callers, loose, iface)
					}
					continue
				}
				fn, _ := p.Info.Defs[fd.Name].(*types.Func)
				if fn != nil && fd.Recv == nil && ReviewedStartup[strings.TrimPrefix(p.Path, w.Mod+"/")+"."+fd.Name.Name].Reason != "" {
					roots[fn] = true
				}
				if fn != nil && fd.Recv == nil && (fd.Name.Name == "init" || fd.Name.Name == "main" && p.Types.Name() == "main") {
					roots[fn] = true
				}
				if fd.Body != nil {
					collect(p, fd.Body, fn, true, callers, loose, iface)
				}
			}
		}
	}
	s := &Startup{ok: map[*types.Func]bool{}}
	for r := range roots {
		s.ok[r] = true
	}
	for changed := true; changed; {
		changed = false
		for fn, edges := range callers {
			if s.ok[fn] || loose[fn] || len(edges) == 0 || fn.Type().(*types.Signature).Recv() != nil && iface[fn.Name()] {
				continue
			}
			all := true
			for _, e := range edges {
				all = all && (e.from == nil && e.live || e.from != nil && e.live && s.ok[e.from])
			}
			if all {
				s.ok[fn], changed = true, true
			}
		}
	}
	return s
}

// Is reports whether fn is startup code.
func (s *Startup) Is(fn *types.Func) bool { return fn != nil && s.ok[fn.Origin()] }

func collect(p *Pkg, root ast.Node, from *types.Func, live bool, callers map[*types.Func][]callEdge, loose map[*types.Func]bool, iface map[string]bool) {
	var walk func(n ast.Node, live bool)
	walk = func(n ast.Node, live bool) {
		asFun := map[ast.Node]bool{}
		ast.Inspect(n, func(m ast.Node) bool {
			switch x := m.(type) {
			case *ast.FuncLit:
				if m != n {
					walk(x.Body, false)
					return false
				}
			case *ast.GoStmt:
				asFun[x.Call] = true
				walk(x.Call, false)
				return false
			case *ast.CallExpr:
				f := ast.Unparen(x.Fun)
				asFun[f] = true
				if s, ok := f.(*ast.SelectorExpr); ok {
					asFun[s.Sel] = true
					if sel := p.Info.Selections[s]; sel != nil && types.IsInterface(sel.Recv()) {
						iface[s.Sel.Name] = true
					}
				}
				if fn := CalleeOf(p.Info, x.Fun); fn != nil {
					fn = fn.Origin()
					callers[fn] = append(callers[fn], callEdge{from, live})
				}
			case *ast.Ident:
				if fn, ok := p.Info.Uses[x].(*types.Func); ok && !asFun[x] {
					loose[fn.Origin()] = true
				}
			}
			return true
		})
	}
	walk(root, live)
}

// CalleeOf resolves the function a call expression names, also through embedding and generic instantiation.
func CalleeOf(info *types.Info, fun ast.Expr) *types.Func {
	switch f := ast.Unparen(fun).(type) {
	case *ast.Ident:
		fn, _ := info.Uses[f].(*types.Func)
		return fn
	case *ast.SelectorExpr:
		if s := info.Selections[f]; s != nil {
			fn, _ := s.Obj().(*types.Func)
			return fn
		}
		fn, _ := info.Uses[f.Sel].(*types.Func)
		return fn
	case *ast.IndexExpr:
		return CalleeOf(info, f.X)
	}
	return nil
}
