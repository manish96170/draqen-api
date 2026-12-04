package main

import "strings"

// forget drops everything recorded about a table: a new table of the same name is a new object.
func (s *tblState) forget(n string) {
	delete(s.parts, n)
	delete(s.known, n)
	delete(s.enabled, n)
	delete(s.forced, n)
	delete(s.policies, n)
	delete(s.grants, n)
}

// move carries the state of a table to its new name (ALTER TABLE ... RENAME TO or SET SCHEMA); a partition keeps its parent, a parent's
// partitions follow it.
func (s *tblState) move(old, to string) {
	if old == to {
		return
	}
	if p := s.parts[old]; p != nil {
		p.name = to
		s.parts[to] = p
	}
	for _, p := range s.parts {
		if p.parent == old {
			p.parent = to
		}
	}
	s.enabled[to], s.forced[to], s.policies[to], s.grants[to], s.known[to] = s.enabled[old], s.forced[old], s.policies[old], s.grants[old], s.known[old]
	s.forget(old)
}

// renamed reads RENAME TO x or SET SCHEMA x at j and returns the new qualified name, or "".
func renamed(t tokens, n string, j int) string {
	schema, base, _ := strings.Cut(n, ".")
	var x string
	if j+2 < len(t) && strings.Contains(t[j+2].Text, ".") {
		nameErr = "a new name containing a dot cannot be analysed"
	}
	switch {
	case word(t, j) == "rename" && word(t, j+1) == "to" && j+2 < len(t):
		x = schema + "." + t[j+2].Text
	case word(t, j) == "set" && word(t, j+1) == "schema" && j+2 < len(t):
		x = t[j+2].Text + "." + base
	}
	return x
}

// bulkSchemas returns the schemas of `ON ALL TABLES IN SCHEMA a, b` (on is the index of ON), or nil.
func bulkSchemas(t tokens, on int) []string {
	if seq(t[on:], "on", "all", "tables", "in", "schema") {
		return nameList(t, on+5)
	}
	return nil
}

// inSchemas lists the known tables of the given schemas.
func (s *tblState) inSchemas(schemas []string) []string {
	var out []string
	for n := range s.known {
		for _, sc := range schemas {
			if strings.HasPrefix(n, sc+".") {
				out = append(out, n)
			}
		}
	}
	return out
}
