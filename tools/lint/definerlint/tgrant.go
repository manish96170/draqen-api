package main

import "strings"

type priv struct {
	name string
	cols []string
}

// privList reads `SELECT, UPDATE (a, b), INSERT` before ON.
func privList(t tokens) []priv {
	var out []priv
	for i := 1; i < len(t); i++ {
		w := word(t, i)
		switch {
		case w == "grant" && word(t, i+1) == "option":
			i += 2
		case w == "for" || w == "privileges" || isPunct(t, i, ","):
		case w != "":
			p := priv{name: w}
			if isPunct(t, i+1, "(") {
				end := closing(t, i+1)
				if end < 0 {
					return out
				}
				for k := i + 2; k < end; k++ {
					if !isPunct(t, k, ",") {
						p.cols = append(p.cols, strings.ToLower(t[k].Text))
					}
				}
				i = end
			}
			out = append(out, p)
		}
	}
	return out
}

// grant records GRANT and REVOKE on tables as grantee|privilege|column facts ("*" is the whole table). Function, schema and sequence forms are
// not tables and are skipped.
func (s *tblState) grant(t tokens) {
	on := onIndex(t)
	if on < 0 {
		return
	}
	i := on + 1
	if schemas := bulkSchemas(t, on); schemas != nil {
		s.apply(t, on, s.inSchemas(schemas))
		return
	}
	if word(t, i) == "table" {
		i++
	} else if w := word(t, i); w == "function" || w == "procedure" || w == "routine" || w == "schema" || w == "sequence" || w == "all" ||
		w == "database" || w == "type" || w == "domain" || w == "language" || w == "foreign" || w == "tablespace" || w == "large" || w == "parameter" {
		return
	}
	s.apply(t, on, tableNames(t, i))
}

func (s *tblState) apply(t tokens, on int, tables []string) {
	rev := word(t, 0) == "revoke"
	ps := privList(t[:on])
	for _, tbl := range tables {
		m := s.grants[tbl]
		if m == nil {
			m = map[string]bool{}
			s.grants[tbl] = m
		}
		for _, r := range roles(t, on) {
			for _, p := range ps {
				apply(m, r, p, rev)
			}
		}
	}
}

func tableNames(t tokens, i int) []string {
	var out []string
	for {
		n, j := qname(t, i)
		if n == "" {
			return out
		}
		out = append(out, n)
		if !isPunct(t, j, ",") {
			return out
		}
		i = j + 1
	}
}

func apply(m map[string]bool, role string, p priv, rev bool) {
	cols := p.cols
	if len(cols) == 0 {
		cols = []string{"*"}
	}
	for _, c := range cols {
		k := role + "|" + p.name + "|" + c
		switch {
		case !rev:
			m[k] = true
		case c == "*":
			for e := range m {
				if strings.HasPrefix(e, role+"|"+p.name+"|") || p.name == "all" && strings.HasPrefix(e, role+"|") {
					delete(m, e)
				}
			}
		default:
			delete(m, k)
		}
	}
}
