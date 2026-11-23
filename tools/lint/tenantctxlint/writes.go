package main

import (
	"go/ast"
	"go/token"
	"strings"
)

var mutating = map[string]bool{"store": true, "set": true, "put": true, "add": true, "delete": true, "remove": true, "swap": true,
	"compareandswap": true, "loadorstore": true, "loadandstore": true, "loadanddelete": true, "push": true, "pop": true, "insert": true,
	"append": true, "reset": true, "clear": true, "update": true, "write": true, "register": true, "setdefault": true, "incr": true, "inc": true}

var startupPrefixes = []string{"main", "register", "configure", "set", "init", "setup", "install", "reset", "shutdown", "close"}

// startup reports the functions that run once at process start or stop (no request data by convention).
func startup(name string) bool {
	l := strings.ToLower(name)
	for _, p := range startupPrefixes {
		if l == p || strings.HasPrefix(l, p) && len(name) > len(p) && name[len(p)] >= 'A' && name[len(p)] <= 'Z' {
			return true
		}
	}
	return false
}

type writer struct {
	pkgs    map[string]*pkgInfo
	p       *pkgInfo
	u       *unit
	fn      string
	paramEv bool
	alias   map[*ast.Object]*pvar
	out     []finding
}

func (w *writer) scan(root ast.Node) {
	for i := 0; i < 2; i++ {
		ast.Inspect(root, func(n ast.Node) bool {
			if as, ok := n.(*ast.AssignStmt); ok && len(as.Lhs) == len(as.Rhs) {
				for i, l := range as.Lhs {
					if id, ok := l.(*ast.Ident); ok && id.Obj != nil {
						if v := w.root(as.Rhs[i]); v != nil {
							w.alias[id.Obj] = v
						}
					}
				}
			}
			return true
		})
	}
	ast.Inspect(root, func(n ast.Node) bool {
		switch x := n.(type) {
		case *ast.AssignStmt:
			if x.Tok != token.DEFINE {
				for _, l := range x.Lhs {
					w.write(w.target(l), x)
				}
			}
		case *ast.IncDecStmt:
			w.write(w.target(x.X), x)
		case *ast.CallExpr:
			w.call(x)
		}
		return true
	})
}

func (w *writer) call(x *ast.CallExpr) {
	if id, ok := x.Fun.(*ast.Ident); ok && id.Obj == nil && (id.Name == "delete" || id.Name == "clear") && len(x.Args) > 0 {
		w.write(w.root(x.Args[0]), x)
	}
	if s, ok := x.Fun.(*ast.SelectorExpr); ok && mutating[strings.ToLower(s.Sel.Name)] {
		w.write(w.root(s.X), x)
	}
	for _, a := range x.Args {
		if u, ok := ast.Unparen(a).(*ast.UnaryExpr); ok && u.Op == token.AND {
			w.write(w.root(u.X), x)
		}
	}
}

func (w *writer) write(v *pvar, at ast.Node) {
	if v == nil {
		return
	}
	v.written = true
	line := w.u.fset.Position(at.Pos()).Line
	where := "in " + w.fn
	if w.fn == "init" {
		where = "in init()"
	}
	switch {
	case nodeEvidence(at) || w.paramEv || varEvidence(v) != "":
		w.out = append(w.out, finding{w.u.rel, line, "tenant-write", "write to package-level " + v.name + " " + where + " touches request or tenant data; keep it in RequestContext or a tenantcache"})
	case !startup(w.fn):
		w.out = append(w.out, finding{w.u.rel, line, "pkg-var-written", "write to package-level " + v.name + " " + where + " outside init and start-up functions"})
	}
}
