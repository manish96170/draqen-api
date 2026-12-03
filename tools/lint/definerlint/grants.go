package main

import (
	"strings"

	"github.com/manish96170/draqen-api/internal/platform/migrate/sqlscan"
)

// onIndex returns the index of the ON that ends the privilege list of a GRANT or REVOKE, or -1.
func onIndex(t tokens) int {
	for i := range t {
		if word(t, i) == "on" {
			return i
		}
	}
	return -1
}

// roles reads the grantees after TO (GRANT) or FROM (REVOKE).
func roles(t tokens, from int) []string {
	for i := from; i < len(t); i++ {
		if w := word(t, i); w == "to" || w == "from" {
			j := i + 1
			if word(t, j) == "group" {
				j++
			}
			return nameList(t, j)
		}
	}
	return nil
}

// grant applies GRANT|REVOKE ... ON FUNCTION|PROCEDURE|ROUTINE and ... ON ALL FUNCTIONS IN SCHEMA to the tracked functions.
func (s *fnState) grant(st sqlscan.Stmt) bool {
	t := st.Toks
	rev := word(t, 0) == "revoke"
	on := onIndex(t)
	if !rev && word(t, 0) != "grant" || on < 0 {
		return false
	}
	isFn, bulk := kindWord(word(t, on+1)), seq(t[on:], "on", "all", "functions", "in", "schema") || seq(t[on:], "on", "all", "procedures", "in", "schema") ||
		seq(t[on:], "on", "all", "routines", "in", "schema")
	if !isFn && !bulk {
		return false
	}
	if rev && seq(t[:on], "grant", "option") || !has(t[:on], "execute", "all") {
		return true
	}
	var targets []*fn
	if bulk {
		for _, schema := range nameList(t, on+5) {
			for _, f := range s.m {
				if strings.HasPrefix(f.name, schema+".") {
					targets = append(targets, f)
				}
			}
		}
	} else {
		targets = s.resolve(t, on+2)
	}
	for _, f := range targets {
		for _, r := range roles(t, on) {
			switch {
			case r == "public":
				f.public = !rev
			case rev:
				delete(f.grantees, r)
			default:
				f.grantees[r] = true
			}
		}
	}
	return true
}

// resolve returns the tracked functions named by `name(args), name2(args)` at i; a bare name selects every overload.
func (s *fnState) resolve(t tokens, i int) []*fn {
	var out []*fn
	for i < len(t) {
		name, j := qname(t, i)
		if name == "" {
			break
		}
		if isPunct(t, j, "(") {
			ps, k := params(t, j)
			if f := s.m[signature(name, ps)]; f != nil {
				out = append(out, f)
			}
			j = k
		} else {
			for _, f := range s.m {
				if f.name == name {
					out = append(out, f)
				}
			}
		}
		if j < 0 || !isPunct(t, j, ",") {
			break
		}
		i = j + 1
	}
	return out
}
