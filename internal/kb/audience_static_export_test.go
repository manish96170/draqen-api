package kb_test

import (
	"fmt"
	"go/ast"
	"go/token"
)

// valueBindings conservatively records same-file declarations by name, including
// locals. Without type information shadowed names may produce false positives.
func valueBindings(f *ast.File) map[string][]ast.Expr {
	bindings := make(map[string][]ast.Expr)
	ast.Inspect(f, func(n ast.Node) bool {
		if spec, ok := n.(*ast.ValueSpec); ok {
			for _, name := range spec.Names {
				bindings[name.Name] = append(bindings[name.Name], spec.Values...)
			}
		}
		return true
	})
	return bindings
}

// protectedValue follows same-file declaration names and literals. Name cycles
// are bounded by seen; this is conservative and is not Go type resolution.
func protectedValue(n ast.Node, bindings map[string][]ast.Expr, seen map[string]bool) bool {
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
		if !ok || seen[id.Name] {
			return true
		}
		values, ok := bindings[id.Name]
		if !ok {
			return true
		}
		seen[id.Name] = true
		for _, value := range values {
			if protectedValue(value, bindings, seen) {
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
	bindings := valueBindings(f)
	for _, decl := range f.Decls {
		switch d := decl.(type) {
		case *ast.GenDecl:
			if d.Tok == token.CONST || d.Tok == token.VAR {
				findings = append(findings, exportedValues(d, fset, rel, bindings)...)
			}
		case *ast.FuncDecl:
			if d.Name.IsExported() && d.Body != nil && exportedReturn(d.Body, bindings) {
				findings = append(findings, fmt.Sprintf("%s:%d: exported function %s returns a protected KB name", rel, fset.Position(d.Pos()).Line, d.Name.Name))
			}
		}
	}
	return findings
}

func exportedValues(d *ast.GenDecl, fset *token.FileSet, rel string, bindings map[string][]ast.Expr) []string {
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
				if protectedValue(value, bindings, map[string]bool{}) {
					findings = append(findings, fmt.Sprintf("%s:%d: exported value %s contains a protected KB name", rel, fset.Position(name.Pos()).Line, name.Name))
					break
				}
			}
		}
	}
	return findings
}

func exportedReturn(body *ast.BlockStmt, bindings map[string][]ast.Expr) bool {
	found := false
	ast.Inspect(body, func(n ast.Node) bool {
		if _, ok := n.(*ast.FuncLit); ok {
			return false
		}
		if ret, ok := n.(*ast.ReturnStmt); ok {
			for _, value := range ret.Results {
				if protectedValue(value, bindings, map[string]bool{}) {
					found = true
					return false
				}
			}
		}
		return !found
	})
	return found
}
