package main

import (
	"github.com/manish96170/draqen-api/internal/platform/migrate/sqlscan"
)

type part struct {
	name, parent, file string
	line               int
}

type tblState struct {
	parts    map[string]*part
	enabled  map[string]bool
	forced   map[string]bool
	policies map[string]map[string]bool // table -> policy names
	grants   map[string]map[string]bool // table -> grantee|privilege|column
	known    map[string]bool            // every table created so far, for ALL TABLES IN SCHEMA
}

func newTblState() *tblState {
	return &tblState{map[string]*part{}, map[string]bool{}, map[string]bool{}, map[string]map[string]bool{}, map[string]map[string]bool{}, map[string]bool{}}
}

// skipOpts steps over IF [NOT] EXISTS and ONLY.
func skipOpts(t tokens, i int) int {
	for {
		switch {
		case word(t, i) == "only":
			i++
		case seq(t[i:min(len(t), i+2)], "if", "exists"):
			i += 2
		case seq(t[i:min(len(t), i+3)], "if", "not", "exists"):
			i += 3
		default:
			return i
		}
	}
}

func (s *tblState) feed(rel string, st sqlscan.Stmt) {
	t := st.Toks
	switch word(t, 0) {
	case "create":
		s.create(rel, st)
	case "alter":
		s.alter(rel, st)
	case "drop":
		s.drop(t)
	case "grant", "revoke":
		s.grant(t)
	}
}

func (s *tblState) create(rel string, st sqlscan.Stmt) {
	t := st.Toks
	if word(t, 1) == "policy" {
		if i := indexWord(t, "on"); i > 0 {
			n, _ := qname(t, i+1)
			if s.policies[n] == nil {
				s.policies[n] = map[string]bool{}
			}
			s.policies[n][t[2].Text] = true
		}
		return
	}
	i := 1
	for _, w := range []string{"unlogged", "temp", "temporary"} {
		if word(t, i) == w {
			i++
		}
	}
	if word(t, i) != "table" {
		return
	}
	n, j := qname(t, skipOpts(t, i+1))
	if n != "" {
		s.known[n] = true
	}
	if n != "" && seq(t[j:min(len(t), j+2)], "partition", "of") {
		p, _ := qname(t, j+2)
		s.parts[n] = &part{n, p, rel, st.Line}
	}
}

func (s *tblState) alter(rel string, st sqlscan.Stmt) {
	t := st.Toks
	if word(t, 1) != "table" {
		return
	}
	n, j := qname(t, skipOpts(t, 2))
	if x := renamed(t, n, j); x != "" {
		s.move(n, x)
		return
	}
	for i := j; i < len(t); i++ {
		switch {
		case seq(t[i:min(len(t), i+2)], "attach", "partition"):
			c, _ := qname(t, i+2)
			s.parts[c] = &part{c, n, rel, st.Line}
		case seq(t[i:min(len(t), i+2)], "detach", "partition"):
			c, _ := qname(t, i+2)
			delete(s.parts, c)
		case seq(t[i:min(len(t), i+4)], "enable", "row", "level", "security"):
			s.enabled[n] = true
		case seq(t[i:min(len(t), i+4)], "disable", "row", "level", "security"):
			s.enabled[n] = false
		case seq(t[i:min(len(t), i+4)], "force", "row", "level", "security") && word(t, i-1) != "no":
			s.forced[n] = true
		case seq(t[i:min(len(t), i+5)], "no", "force", "row", "level", "security"):
			s.forced[n] = false
		}
	}
}

func (s *tblState) drop(t tokens) {
	switch word(t, 1) {
	case "table":
		for _, n := range tableNames(t, skipOpts(t, 2)) {
			s.forget(n)
		}
	case "policy":
		if i := indexWord(t, "on"); i > 0 {
			n, _ := qname(t, i+1)
			if k := skipOpts(t, 2); k < len(t) {
				delete(s.policies[n], t[k].Text) // DROP POLICY IF EXISTS of an absent policy changes nothing
			}
		}
	}
}
