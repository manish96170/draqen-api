package main

import (
	"go/ast"
	"go/token"
	"strconv"

	"github.com/manish96170/draqen-api/tools/lint/lintkit"
)

// switchFindings reports role-switching statements outside internal/platform/db: draqen_system is not a member of draqen_app, so the
// switch fails, and a pooled connection must never carry a role from one request to the next.
func switchFindings(fset *token.FileSet, file *ast.File, rel string) []finding {
	var out []finding
	ast.Inspect(file, func(n ast.Node) bool {
		if l, ok := n.(*ast.BasicLit); ok && l.Kind == token.STRING {
			if s, err := strconv.Unquote(l.Value); err == nil && roleSwitch.MatchString(s) {
				out = append(out, finding{rel, "role-switch", "role switching belongs to internal/platform/db; use db.Claim (two pools)", fset.Position(l.Pos()).Line, lintkit.FuncAt(file, l.Pos())})
			}
		}
		return true
	})
	return out
}
