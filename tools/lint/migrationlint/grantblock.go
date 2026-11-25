package main

import (
	"github.com/manish96170/draqen-api/internal/platform/migrate"
	"github.com/manish96170/draqen-api/internal/platform/migrate/sqlscan"
)

// grantBlockAfter is the roles migration (F00-U58): every later migration states the privileges of the tables and functions it creates itself.
// There is no ALTER DEFAULT PRIVILEGES (it classifies as unclassified and is refused), so a table or function without its own explicit GRANT or REVOKE
// would silently have no runtime grant (a table) or EXECUTE for PUBLIC (a function), or whatever an earlier default gave it.
const grantBlockAfter = 20260101000500

// requireGrantBlock is switched on by the command (main); the unit tests of the other rules use throw-away trees without grants.
var requireGrantBlock = false

// grantTargets reads the object list of GRANT|REVOKE ... ON [TABLE|FUNCTION|...] obj[, obj] TO|FROM role. kind is "table" (also the default), "func"
// (function, procedure, routine), "bulk" (ALL ... IN SCHEMA, never an explicit block) or "other". ok is false when the list cannot be read.
func grantTargets(t []sqlscan.Token) (kind string, names []string, ok bool) {
	i := 0
	for ; i < len(t) && !t[i].Is("on"); i++ {
	}
	if i >= len(t) {
		return "", nil, false
	}
	j := i + 1
	switch w := word(t, j); {
	case w == "table":
		kind, j = "table", j+1
	case w == "function" || w == "procedure" || w == "routine":
		kind, j = "func", j+1
	case w == "all":
		return "bulk", nil, true
	case w == "sequence" || w == "schema" || w == "database" || w == "type" || w == "domain" || w == "language" || w == "foreign" || w == "tablespace" || w == "large" || w == "parameter":
		return "other", nil, true
	default:
		kind = "table"
	}
	for {
		n, k := qname(t, j)
		if n == "" {
			return kind, nil, false
		}
		if kind == "func" {
			if k >= len(t) || t[k].Kind != sqlscan.Punct || t[k].Text != "(" {
				return kind, nil, false
			}
			n += "(" + argTypes(t, k) + ")"
			for depth := 0; k < len(t); k++ {
				if t[k].Kind == sqlscan.Punct && t[k].Text == "(" {
					depth++
				} else if t[k].Kind == sqlscan.Punct && t[k].Text == ")" {
					if depth--; depth == 0 {
						k++
						break
					}
				}
			}
		}
		names = append(names, n)
		if k < len(t) && t[k].Kind == sqlscan.Punct && t[k].Text == "," {
			j = k + 1
			continue
		}
		return kind, names, k < len(t) && (t[k].Is("to") || t[k].Is("from"))
	}
}

// createdObject returns the kind ("table" or "func") and normalized name of a CREATE TABLE, FUNCTION or PROCEDURE statement.
func createdObject(st sqlscan.Stmt, info Info) (string, string) {
	switch {
	case info.Kind == "create_table":
		return "table", info.Table
	case info.Kind == "create_other" && (info.Obj == "function" || info.Obj == "procedure"):
		for i, k := range st.Toks {
			if k.Is(info.Obj) {
				n, j := qname(st.Toks, i+1)
				return "func", n + "(" + argTypes(st.Toks, j) + ")"
			}
		}
	}
	return "", ""
}

// grantees returns the role names after TO (GRANT) or FROM (REVOKE) of a statement.
func grantees(t []sqlscan.Token) []string {
	for i, k := range t {
		if k.Is("to") || k.Is("from") {
			names, _ := nameList(t, i+1)
			return names
		}
	}
	return nil
}

// revokesPublicExecute reports whether the statement is REVOKE [EXECUTE|ALL [PRIVILEGES]] ON FUNCTION ... FROM PUBLIC (not GRANT OPTION FOR).
func revokesPublicExecute(t []sqlscan.Token) bool {
	return word(t, 0) == "revoke" && !seq(t, "grant", "option") && hasWord(t, "execute", "all") && inList(grantees(t), "public")
}

func grantBlock(rel string, f migrate.File, made, granted []sqlscan.Stmt) []finding {
	if !requireGrantBlock || f.Version <= grantBlockAfter {
		return nil
	}
	var out []finding
	covered := map[string]bool{}
	for _, g := range granted {
		kind, names, ok := grantTargets(g.Toks)
		if !ok && hasWord(g.Toks, "on") {
			out = append(out, finding{rel, g.Line, "grant-block", "cannot read the object list of this GRANT or REVOKE; write ON [TABLE|FUNCTION] schema.name[(argument types)] TO|FROM role"})
		}
		if word(g.Toks, 0) == "grant" && inList(grantees(g.Toks), "public") {
			out = append(out, finding{rel, g.Line, "grant-public", "granting to PUBLIC is refused; name the roles"})
		}
		for _, n := range names {
			if kind != "func" || revokesPublicExecute(g.Toks) {
				covered[kind+" "+n] = true
			}
		}
	}
	for _, st := range made {
		info, _ := classify(st)
		kind, name := createdObject(st, info)
		if kind == "" || covered[kind+" "+name] {
			continue
		}
		what := "GRANT or REVOKE ON TABLE naming exactly this schema-qualified object"
		if kind == "func" {
			what = "REVOKE ALL ON FUNCTION with this exact argument list FROM PUBLIC (PostgreSQL grants EXECUTE to PUBLIC by default)"
		}
		out = append(out, finding{rel, st.Line, "grant-block", kind + " " + name + " has no " + what + " in this file (explicit grant block per migration)"})
	}
	return out
}
