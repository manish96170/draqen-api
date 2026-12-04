package main

import (
	"fmt"

	"github.com/manish96170/draqen-api/internal/platform/migrate/sqlscan"
)

// alter handles ALTER FUNCTION|PROCEDURE|ROUTINE; a function altered into SECURITY DEFINER is tracked like a created one.
func (s *fnState) alter(rel string, st sqlscan.Stmt) (bool, error) {
	t := st.Toks
	if word(t, 0) != "alter" || !kindWord(word(t, 1)) {
		return false, nil
	}
	name, j := qname(t, 2)
	if name == "" || !isPunct(t, j, "(") {
		return true, fmt.Errorf("%s:%d: cannot read the function name and argument list", rel, st.Line)
	}
	ps, k := params(t, j)
	if k < 0 {
		return true, fmt.Errorf("%s:%d: unbalanced argument list", rel, st.Line)
	}
	key := signature(name, ps)
	f := s.m[key]
	if f == nil {
		f = &fn{key: key, name: name, params: ps, public: true, grantees: map[string]bool{}, file: rel, line: st.Line}
		s.m[key], s.order = f, append(s.order, key)
	}
	applyAttrs(t[k:], f, true)
	return true, nil
}

// drop handles DROP FUNCTION|PROCEDURE|ROUTINE [IF EXISTS] list; a name without an argument list drops every overload.
func (s *fnState) drop(st sqlscan.Stmt) bool {
	t := st.Toks
	if word(t, 0) != "drop" || !kindWord(word(t, 1)) {
		return false
	}
	i := 2
	if seq(t[i:min(len(t), i+2)], "if", "exists") {
		i += 2
	}
	for i < len(t) {
		name, j := qname(t, i)
		if name == "" {
			break
		}
		if isPunct(t, j, "(") {
			ps, k := params(t, j)
			delete(s.m, signature(name, ps))
			j = k
		} else {
			for key, f := range s.m {
				if f.name == name {
					delete(s.m, key)
				}
			}
		}
		if j < 0 || !isPunct(t, j, ",") {
			break
		}
		i = j + 1
	}
	return true
}
