package main

import (
	"go/ast"
	"strings"
	"unicode"

	"github.com/manish96170/draqen-api/tools/lint/lintkit"
)

var tenantWords = map[string]bool{"workspace": true, "tenant": true, "ws": true, "actor": true, "member": true, "session": true,
	"credential": true, "principal": true, "request": true, "req": true, "user": true, "customer": true, "claim": true, "company": true}

// splitWords lower-cases a camelCase, PascalCase or snake_case name into singular words (plural s dropped).
func splitWords(name string) []string {
	var words []string
	var cur []rune
	flush := func() {
		if len(cur) > 0 {
			w := strings.ToLower(string(cur))
			if len(w) > 3 && strings.HasSuffix(w, "s") && !strings.HasSuffix(w, "ss") {
				w = w[:len(w)-1]
			}
			words, cur = append(words, w), nil
		}
	}
	rs := []rune(name)
	for i, r := range rs {
		switch {
		case r == '_' || !unicode.IsLetter(r) && !unicode.IsDigit(r):
			flush()
		case unicode.IsUpper(r) && len(cur) > 0 && (!unicode.IsUpper(rs[i-1]) || i+1 < len(rs) && unicode.IsLower(rs[i+1])):
			flush()
			cur = append(cur, r)
		default:
			cur = append(cur, r)
		}
	}
	flush()
	return words
}

func wordsHit(name string) bool {
	for _, w := range splitWords(name) {
		if tenantWords[w] {
			return true
		}
	}
	return false
}

// nodeEvidence reports whether any identifier or selector name inside n carries a tenant word.
func nodeEvidence(n ast.Node) bool {
	hit := false
	ast.Inspect(n, func(m ast.Node) bool {
		if id, ok := m.(*ast.Ident); ok && wordsHit(id.Name) {
			hit = true
		}
		return !hit
	})
	return hit
}

var tenantPkgTypes = map[string]map[string]bool{"context": {"Context": true}, "net/http": {"Request": true, "ResponseWriter": true,
	"Header": true, "Cookie": true}, "sync": {"Pool": true, "Map": true}, "sync/atomic": {"Value": true}, "github.com/google/uuid": {"UUID": true}}

func tenantPkg(p string) bool {
	return strings.HasSuffix(p, "/reqctx") || strings.HasSuffix(p, "/tenancy")
}

// typeEvidence reports whether a type expression can hold request or tenant data: tenant-named types, request and tenant
// packages, sync pools and maps, and untyped any or interface{} values.
func typeEvidence(e ast.Expr, im lintkit.Imports) bool {
	hit := false
	ast.Inspect(e, func(n ast.Node) bool {
		switch x := n.(type) {
		case *ast.SelectorExpr:
			if id, ok := x.X.(*ast.Ident); ok {
				p := im.Pkg(id)
				hit = hit || tenantPkgTypes[p][x.Sel.Name] || tenantPkg(p)
			}
		case *ast.Ident:
			hit = hit || wordsHit(x.Name) || x.Name == "any" && x.Obj == nil
			for _, p := range im.Dot {
				hit = hit || x.Obj == nil && tenantPkgTypes[p][x.Name] || tenantPkg(p)
			}
		case *ast.InterfaceType:
			hit = hit || len(x.Methods.List) == 0
		}
		return !hit
	})
	return hit
}

// paramEvidence reports whether a function takes a request-scoped value (context, request, tenant types) or tenant-named parameters.
func paramEvidence(fd *ast.FuncDecl, im lintkit.Imports) bool {
	hit := false
	ast.Inspect(fd, func(n ast.Node) bool {
		if f, ok := n.(*ast.FieldList); ok && f != nil {
			for _, fl := range f.List {
				for _, id := range fl.Names {
					hit = hit || wordsHit(id.Name)
				}
				if _, isFn := fl.Type.(*ast.FuncType); !isFn {
					hit = hit || typeEvidenceNoAny(fl.Type, im)
				}
			}
		}
		return !hit
	})
	return hit
}

func typeEvidenceNoAny(e ast.Expr, im lintkit.Imports) bool {
	hit := false
	ast.Inspect(e, func(n ast.Node) bool {
		if x, ok := n.(*ast.SelectorExpr); ok {
			if id, ok := x.X.(*ast.Ident); ok {
				p := im.Pkg(id)
				hit = hit || p == "context" && x.Sel.Name == "Context" || p == "net/http" && tenantPkgTypes[p][x.Sel.Name] || tenantPkg(p)
			}
		}
		return !hit
	})
	return hit
}
