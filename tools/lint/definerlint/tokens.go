package main

import (
	"strconv"
	"strings"

	"github.com/manish96170/draqen-api/internal/platform/migrate/sqlscan"
)

type tokens = []sqlscan.Token

func word(t tokens, i int) string {
	if i >= 0 && i < len(t) && t[i].Kind == sqlscan.Word {
		return t[i].Text
	}
	return ""
}

func isPunct(t tokens, i int, p string) bool {
	return i >= 0 && i < len(t) && t[i].Kind == sqlscan.Punct && t[i].Text == p
}

func has(t tokens, ws ...string) bool {
	for i := range t {
		for _, w := range ws {
			if word(t, i) == w {
				return true
			}
		}
	}
	return false
}

// seq reports whether the words ws appear consecutively in t.
func seq(t tokens, ws ...string) bool {
	for i := range t {
		ok := true
		for j, w := range ws {
			if word(t, i+j) != w {
				ok = false
				break
			}
		}
		if ok {
			return true
		}
	}
	return false
}

// qname reads `name` or `schema.name` at i; an unqualified name belongs to public, and is refused after a search_path change (nameErr); a quoted name with a dot is refused too. next is the index after it.
func qname(t tokens, i int) (string, int) {
	id := func(j int) (string, bool) {
		if j < len(t) && (t[j].Kind == sqlscan.Word || t[j].Kind == sqlscan.Ident) {
			return t[j].Text, true
		}
		return "", false
	}
	a, ok := id(i)
	if !ok {
		return "", i
	}
	for _, k := range t[i:min(len(t), i+3)] {
		if k.Kind == sqlscan.Ident && strings.Contains(k.Text, ".") {
			nameErr = "a quoted identifier containing a dot cannot be analysed (the lint keys objects as schema.name)"
		}
	}
	if isPunct(t, i+1, ".") {
		if b, ok := id(i + 2); ok {
			return a + "." + b, i + 3
		}
		return "", i
	}
	if pathSet {
		nameErr = "unqualified name after a search_path change: qualify the schema"
	}
	return "public." + a, i + 1
}

// closing returns the index of the parenthesis that closes the one at i, or -1.
func closing(t tokens, i int) int {
	for d, j := 0, i; j < len(t); j++ {
		if isPunct(t, j, "(") {
			d++
		} else if isPunct(t, j, ")") {
			if d--; d == 0 {
				return j
			}
		}
	}
	return -1
}

// nameList reads `a, b, c` of plain names starting at i.
func nameList(t tokens, i int) []string {
	var out []string
	for {
		saved := pathSet
		pathSet = false // roles and schema names are not resolved through the search_path
		n, j := qname(t, i)
		pathSet = saved
		if n == "" {
			return out
		}
		out = append(out, strings.TrimPrefix(n, "public."))
		if !isPunct(t, j, ",") {
			return out
		}
		i = j + 1
	}
}

func join(s []string) string { return strings.Join(s, ", ") }

func itoa(n int) string { return strconv.Itoa(n) }
