package main

import (
	"go/ast"
	"strings"
	"unicode"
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

// nodeEvidence reports whether any identifier inside n carries a tenant word.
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
