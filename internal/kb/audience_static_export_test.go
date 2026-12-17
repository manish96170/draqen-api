package kb_test

import (
	"fmt"
	"go/ast"
	"go/token"
)

// protectedValue follows same-file variable and constant references as well as
// literals in an expression. Object cycles are bounded by seen.
func protectedValue(n ast.Node, seen map[*ast.Object]bool) bool {
	found := false
	ast.Inspect(n, func(n ast.Node) bool {
		if found || n == nil {
			return false
		}
		if lit, ok := n.(*ast.BasicLit); ok && lit.Kind == token.STRING {
			found = containsProtectedLiteral(lit)
			return false
		}
		id, ok := n.(*ast.Ident)
		if !ok || id.Obj == nil || seen[id.Obj] {
			return true
		}
		spec, ok := id.Obj.Decl.(*ast.ValueSpec)
		if !ok {
			return true
		}
		seen[id.Obj] = true
		for _, value := range spec.Values {
			if protectedValue(value, seen) {
				found = true
				break
			}
		}
		return false
	})
	return found
}

func exportedKBViolations(f *ast.File, fset *token.FileSet, rel string) []string {
	var findings []string
	for _, decl := range f.Decls {
		switch d := decl.(type) {
		case *ast.GenDecl:
			if d.Tok == token.CONST || d.Tok == token.VAR {
				findings = append(findings, exportedValues(d, fset, rel)...)
			}
		case *ast.FuncDecl:
			if d.Name.IsExported() && d.Body != nil && exportedReturn(d.Body) {
				findings = append(findings, fmt.Sprintf("%s:%d: exported function %s returns a protected KB name", rel, fset.Position(d.Pos()).Line, d.Name.Name))
			}
		}
	}
	return findings
}

func exportedValues(d *ast.GenDecl, fset *token.FileSet, rel string) []string {
	var findings []string
	var previous []ast.Expr
	for _, raw := range d.Specs {
		spec, ok := raw.(*ast.ValueSpec)
		if !ok {
			continue
		}
		values := spec.Values
		if d.Tok == token.CONST && len(values) == 0 {
			values = previous
		} else {
			previous = values
		}
		for _, name := range spec.Names {
			if !name.IsExported() {
				continue
			}
			for _, value := range values {
				if protectedValue(value, map[*ast.Object]bool{}) {
					findings = append(findings, fmt.Sprintf("%s:%d: exported value %s contains a protected KB name", rel, fset.Position(name.Pos()).Line, name.Name))
					break
				}
			}
		}
	}
	return findings
}

func exportedReturn(body *ast.BlockStmt) bool {
	found := false
	ast.Inspect(body, func(n ast.Node) bool {
		if _, ok := n.(*ast.FuncLit); ok {
			return false
		}
		if ret, ok := n.(*ast.ReturnStmt); ok {
			for _, value := range ret.Results {
				if protectedValue(value, map[*ast.Object]bool{}) {
					found = true
					return false
				}
			}
		}
		return !found
	})
	return found
}
