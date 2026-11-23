package main

import (
	"fmt"
	"go/ast"
	"go/token"
	"sort"
	"strings"
)

func run(root string) (out []finding, err error) {
	pkgs, err := load(root)
	if err != nil {
		return nil, err
	}
	defer func() {
		if r := recover(); r != nil {
			out, err = nil, fmt.Errorf("internal error, refusing to pass: %v", r)
		}
	}()
	for _, p := range pkgs {
		for _, u := range p.files {
			for _, d := range u.file.Decls {
				w := &writer{pkgs: pkgs, p: p, u: u, fn: "init", alias: map[*ast.Object]*pvar{}}
				switch x := d.(type) {
				case *ast.FuncDecl:
					if x.Body == nil {
						continue
					}
					w.fn, w.paramEv = x.Name.Name, paramEvidence(x, u.im)
				case *ast.GenDecl:
					if x.Tok != token.VAR {
						continue
					}
				default:
					continue
				}
				w.scan(d)
				out = append(out, w.out...)
				out = append(out, tierFindings(u, d)...)
			}
		}
	}
	out = append(out, varFindings(pkgs)...)
	sort.Slice(out, func(i, j int) bool { return out[i].String() < out[j].String() })
	return out, nil
}

// tierName reports an expression that names a tier: tier, Tier, placementTier, x.Tier, x.Tier().
func tierName(e ast.Expr) bool {
	switch x := ast.Unparen(e).(type) {
	case *ast.Ident:
		return lastWord(x.Name) == "tier"
	case *ast.SelectorExpr:
		return lastWord(x.Sel.Name) == "tier"
	case *ast.CallExpr:
		return tierName(x.Fun)
	}
	return false
}

func lastWord(s string) string {
	w := splitWords(s)
	if len(w) == 0 {
		return ""
	}
	return w[len(w)-1]
}

var tierCompare = map[string]bool{"EqualFold": true, "Equal": true, "Compare": true, "Contains": true, "HasPrefix": true, "HasSuffix": true, "Index": true}

// tierFindings flags branching on a tier outside internal/platform/db (F00 16.1 rule 3).
func tierFindings(u *unit, d ast.Decl) (out []finding) {
	if strings.HasPrefix(u.rel, "internal/platform/db/") {
		return nil
	}
	add := func(n ast.Node) {
		out = append(out, finding{u.rel, u.fset.Position(n.Pos()).Line, "tier-branch", "branching on a tier outside internal/platform/db; tiers differ only in DSN, search_path and role"})
	}
	ast.Inspect(d, func(n ast.Node) bool {
		switch x := n.(type) {
		case *ast.BinaryExpr:
			if (x.Op == token.EQL || x.Op == token.NEQ) && (tierName(x.X) || tierName(x.Y)) {
				add(x)
			}
		case *ast.CallExpr:
			if s, ok := x.Fun.(*ast.SelectorExpr); ok && tierCompare[s.Sel.Name] {
				for _, a := range x.Args {
					if tierName(a) {
						add(x)
						break
					}
				}
			}
		case *ast.SwitchStmt:
			if x.Tag != nil && tierName(x.Tag) {
				add(x)
			}
		}
		return true
	})
	return out
}
