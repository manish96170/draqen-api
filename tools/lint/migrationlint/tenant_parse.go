package main

import "github.com/manish96170/draqen-api/internal/platform/migrate/sqlscan"

// split cuts t at top-level commas and returns the groups.
func split(t []sqlscan.Token) [][]sqlscan.Token {
	var out [][]sqlscan.Token
	depth, from := 0, 0
	for i, k := range t {
		switch {
		case k.Kind == sqlscan.Punct && k.Text == "(":
			depth++
		case k.Kind == sqlscan.Punct && k.Text == ")":
			depth--
		case k.Kind == sqlscan.Punct && k.Text == "," && depth == 0:
			out, from = append(out, t[from:i]), i+1
		}
	}
	return append(out, t[from:])
}

// parens returns the tokens inside the first balanced (...) at or after i, and the index after it.
func parens(t []sqlscan.Token, i int) ([]sqlscan.Token, int) {
	for i < len(t) && !(t[i].Kind == sqlscan.Punct && t[i].Text == "(") {
		i++
	}
	depth := 0
	for j := i; j < len(t); j++ {
		if t[j].Kind == sqlscan.Punct && t[j].Text == "(" {
			depth++
		} else if t[j].Kind == sqlscan.Punct && t[j].Text == ")" {
			if depth--; depth == 0 {
				return t[i+1 : j], j + 1
			}
		}
	}
	return nil, len(t)
}

func names(t []sqlscan.Token) (out []string) {
	for _, g := range split(t) {
		if len(g) > 0 && (g[0].Kind == sqlscan.Word || g[0].Kind == sqlscan.Ident) {
			out = append(out, g[0].Text)
		}
	}
	return out
}

func contains(ss []string, s string) bool {
	for _, x := range ss {
		if x == s {
			return true
		}
	}
	return false
}

func indexCols(t []sqlscan.Token) []sqlscan.Token {
	for i, k := range t {
		if k.Is("on") {
			body, _ := parens(t, i)
			return body
		}
	}
	return nil
}

func hasKey(cols []string) bool {
	return len(cols) == 2 && contains(cols, "workspace_id") && contains(cols, "id")
}

func (ts *tenants) action(tb *table, act []sqlscan.Token) {
	switch {
	case seq(act, "enable", "row", "level", "security"):
		tb.rls = true
	case seq(act, "force", "row", "level", "security") && !seq(act, "no", "force"):
		tb.force = true
	case word(act, 0) == "add":
		a := act[1:]
		if word(a, 0) == "column" {
			a = a[1:]
			a = a[skipWords(a, 0, "if", "not", "exists"):]
		}
		ts.element(tb, a)
	}
}

// readRef reads `references target [(cols)]` starting at the references keyword index j.
func readRef(el []sqlscan.Token, j int, cols []string) fk {
	ref, k := qname(el, j+1)
	f := fk{cols: cols, ref: ref}
	if k < len(el) && el[k].Kind == sqlscan.Punct && el[k].Text == "(" {
		body, _ := parens(el, k)
		f.refCols = names(body)
	}
	return f
}

func skipTo(t []sqlscan.Token, i int, w string) int {
	for i < len(t) && !t[i].Is(w) {
		i++
	}
	return i
}
