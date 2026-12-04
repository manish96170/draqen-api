package main

import (
	"fmt"
	"strings"

	"github.com/manish96170/draqen-api/internal/platform/migrate/sqlscan"
)

type fn struct {
	key, name string
	params    []param
	definer   bool
	vol       string // stable, volatile or immutable; empty when not set
	sp        []string
	hasSP     bool
	owner     string
	public    bool
	grantees  map[string]bool
	moved     bool
	file      string
	line      int
}

type fnState struct {
	m     map[string]*fn
	order []string
	seen  int  // CREATE FUNCTION and PROCEDURE statements analysed
	role  bool // inside SET LOCAL ROLE definer ... RESET ROLE: created functions are owned by the definer
}

func newFnState() *fnState { return &fnState{m: map[string]*fn{}} }

func kindWord(w string) bool { return w == "function" || w == "procedure" || w == "routine" }

// create handles CREATE [OR REPLACE] FUNCTION|PROCEDURE; ok is false when the statement is something else.
func (s *fnState) create(rel string, st sqlscan.Stmt) (bool, error) {
	t := st.Toks
	i := 1
	if seq(t[:min(len(t), 3)], "create", "or", "replace") {
		i = 3
	}
	if word(t, 0) != "create" || (word(t, i) != "function" && word(t, i) != "procedure") {
		return false, nil
	}
	name, j := qname(t, i+1)
	if name == "" || !isPunct(t, j, "(") {
		return true, fmt.Errorf("%s:%d: cannot read the function name and argument list", rel, st.Line)
	}
	ps, k := params(t, j)
	if k < 0 {
		return true, fmt.Errorf("%s:%d: unbalanced argument list", rel, st.Line)
	}
	s.seen++
	key := signature(name, ps)
	f := s.m[key]
	if f == nil {
		f = &fn{key: key, name: name, public: true, grantees: map[string]bool{}}
		s.m[key], s.order = f, append(s.order, key)
	}
	f.params, f.file, f.line = ps, rel, st.Line
	f.definer, f.vol, f.hasSP, f.sp = false, "", false, nil
	applyAttrs(t[k:], f, false)
	if s.role {
		f.owner = definerRole
	}
	return true, nil
}

// applyAttrs reads the attributes of a CREATE or ALTER FUNCTION: SECURITY, SET and RESET search_path, volatility and (ALTER) OWNER TO.
func applyAttrs(t tokens, f *fn, alter bool) {
	for i := range t {
		switch word(t, i) {
		case "security":
			f.definer = word(t, i+1) == "definer" || f.definer && word(t, i+1) != "invoker"
		case "volatile", "stable", "immutable":
			f.vol = word(t, i)
		case "set":
			if word(t, i+1) == "search_path" {
				f.hasSP, f.sp = true, searchPath(t, i+2)
			} else if alter && word(t, i+1) == "schema" {
				f.moved = true
			}
		case "reset":
			if w := word(t, i+1); w == "search_path" || w == "all" {
				f.hasSP, f.sp = false, nil
			}
		case "owner":
			if alter && word(t, i+1) == "to" && i+2 < len(t) {
				f.owner = t[i+2].Text
			}
		case "rename":
			f.moved = f.moved || alter
		}
	}
}

// searchPath reads `= a, b` or `TO a, b` after SET search_path; FROM CURRENT is recorded as an unreadable value.
func searchPath(t tokens, i int) []string {
	if word(t, i) == "from" {
		return []string{"<from current>"}
	}
	if !isPunct(t, i, "=") && word(t, i) != "to" {
		return []string{"<unreadable>"}
	}
	var out []string
	for i++; i < len(t); i += 2 {
		k := t[i].Kind
		if k != sqlscan.Word && k != sqlscan.Ident && k != sqlscan.String {
			break
		}
		out = append(out, strings.ToLower(t[i].Text))
		if !isPunct(t, i+1, ",") {
			break
		}
	}
	return out
}
