package main

import (
	"fmt"
	"go/ast"
	"regexp"
	"sort"
	"strings"
)

// isSystemOpts reports an expression that stands for system transaction options: a TxOptions literal with System: true, a call to a
// same-package function returning one, or a local variable assigned from either.
func (ps *pkgScan) isSystemOpts(e ast.Expr) bool {
	switch x := e.(type) {
	case *ast.CompositeLit:
		return hasSystemLiteral(x)
	case *ast.CallExpr:
		for _, g := range ps.fns[calleeName(x)] {
			if g.provider {
				return true
			}
		}
	case *ast.Ident:
		if a, ok := declAssign(x); ok {
			return ps.isSystemOpts(a)
		}
	}
	return false
}

func declAssign(id *ast.Ident) (ast.Expr, bool) {
	if id.Obj == nil {
		return nil, false
	}
	if as, ok := id.Obj.Decl.(*ast.AssignStmt); ok && len(as.Lhs) == len(as.Rhs) {
		for i, l := range as.Lhs {
			if li, ok := l.(*ast.Ident); ok && li.Name == id.Name {
				return as.Rhs[i], true
			}
		}
	}
	return nil, false
}

// region is code that runs as the system role: a function literal passed next to system options, or a whole function called from one.
type region struct {
	node ast.Node
	fn   *fnInfo
}

// regions finds the system callbacks of a function and then everything they call inside the package, by name.
func (ps *pkgScan) regions(all []*fnInfo) []region {
	var out []region
	seen := map[*fnInfo]bool{}
	for _, f := range all {
		ast.Inspect(f.decl.Body, func(n ast.Node) bool {
			c, ok := n.(*ast.CallExpr)
			if !ok || !anyArg(c, ps.isSystemOpts) {
				return true
			}
			for _, a := range c.Args {
				if lit, ok := a.(*ast.FuncLit); ok {
					out = append(out, region{lit.Body, f})
				}
			}
			return true
		})
	}
	for i := 0; i < len(out); i++ {
		ast.Inspect(out[i].node, func(n ast.Node) bool {
			if c, ok := n.(*ast.CallExpr); ok {
				for _, g := range ps.fns[calleeName(c)] {
					if !seen[g] {
						seen[g] = true
						out = append(out, region{g.decl.Body, g})
					}
				}
			}
			return true
		})
	}
	return out
}

func anyArg(c *ast.CallExpr, f func(ast.Expr) bool) bool {
	for _, a := range c.Args {
		if f(a) {
			return true
		}
	}
	return false
}

func calleeName(c *ast.CallExpr) string {
	switch f := c.Fun.(type) {
	case *ast.Ident:
		return f.Name
	case *ast.SelectorExpr:
		return f.Sel.Name
	}
	return ""
}

func tableRef(tables map[string]bool) *regexp.Regexp {
	names := make([]string, 0, len(tables))
	for t := range tables {
		names = append(names, regexp.QuoteMeta(t))
	}
	sort.Strings(names)
	return regexp.MustCompile(`(?i)\b(from|join|into|update|truncate|table)\s+(?:public\.)?(` + strings.Join(names, "|") + `)\b`)
}

func (ps *pkgScan) systemFindings(all []*fnInfo, tenant map[string]bool) []finding {
	if len(tenant) == 0 {
		return nil
	}
	re := tableRef(tenant)
	var out []finding
	seen := map[string]bool{}
	for _, r := range ps.regions(all) {
		ast.Inspect(r.node, func(n ast.Node) bool {
			e, ok := n.(ast.Expr)
			if !ok {
				return true
			}
			switch e.(type) {
			case *ast.BasicLit, *ast.Ident:
			default:
				return true
			}
			for _, m := range re.FindAllStringSubmatch(ps.text(e, 0), -1) {
				t, line := strings.ToLower(m[2]), r.fn.fset.Position(e.Pos()).Line
				if k := fmt.Sprint(r.fn.rel, line, t); !seen[k] {
					seen[k] = true
					out = append(out, finding{r.fn.rel, "system-tenant-table", "system-role code names tenant table " + t + ": read and write it as draqen_app after the claim (db.Claim)", line, siteOf(r.fn.decl)})
				}
			}
			return true
		})
	}
	return out
}

func siteOf(fd *ast.FuncDecl) string {
	if fd.Recv == nil || len(fd.Recv.List) == 0 {
		return fd.Name.Name
	}
	t := fd.Recv.List[0].Type
	for {
		switch x := t.(type) {
		case *ast.StarExpr:
			t = x.X
		case *ast.IndexExpr:
			t = x.X
		case *ast.IndexListExpr:
			t = x.X
		case *ast.Ident:
			return x.Name + "." + fd.Name.Name
		default:
			return fd.Name.Name
		}
	}
}
