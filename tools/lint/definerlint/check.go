package main

import (
	"fmt"
	"regexp"
	"strings"
)

type finding struct {
	File string
	Line int
	Rule string
	Msg  string
}

func (f finding) String() string { return fmt.Sprintf("%s:%d: %s: %s", f.File, f.Line, f.Rule, f.Msg) }

var wsName = regexp.MustCompile(`workspace|(^|_)(ws|tenant)(_|id|uuid|$)`)

const definerRole = "draqen_definer"

// checkFns applies the inventory rules to the final state of every SECURITY DEFINER function. complete is true for a whole tree: then an
// inventory row of a shipped function with no definition is a finding too.
func checkFns(s *fnState, complete bool) (out []finding, definers int) {
	done := map[string]bool{}
	found := map[string]bool{}
	planned := map[string]string{} // a row without a signature admits exactly one function identity
	for _, key := range s.order {
		f := s.m[key]
		if f == nil || done[key] || !f.definer {
			continue
		}
		done[key] = true
		definers++
		add := func(rule, msg string) { out = append(out, finding{f.file, f.line, rule, f.key + ": " + msg}) }
		e := find(f.name, f.key)
		if e == nil {
			add("inventory", "SECURITY DEFINER function is not in the inventory of data-model/01 3.0.3 (add the row there and in inventory.go in the same PR)")
		} else if first, dup := planned[e.Name]; dup && e.Sig == "" && first != f.key {
			add("inventory", "second overload of "+e.Name+" (the row admits only "+first+"; pin the signature in the inventory row)")
		} else {
			found[e.Name], planned[e.Name] = true, f.key
		}
		out = append(out, checkAttrs(f, e)...)
	}
	if complete {
		for _, e := range inventory {
			if e.Sig != "" && !found[e.Name] {
				out = append(out, finding{"db/migrations", 1, "inventory-missing", e.Sig + " is listed as shipped but no migration defines it as SECURITY DEFINER"})
			}
		}
	}
	return out, definers
}

func checkAttrs(f *fn, e *entry) []finding {
	var out []finding
	add := func(rule, msg string) { out = append(out, finding{f.file, f.line, rule, f.key + ": " + msg}) }
	if msg := badSearchPath(f); msg != "" {
		add("search-path", msg)
	}
	if f.public {
		add("public-execute", "still executable by PUBLIC at the end of the tree (needs REVOKE ALL ON FUNCTION with this exact signature FROM PUBLIC and no later grant to PUBLIC)")
	}
	if f.owner != definerRole {
		add("owner", "owner is not "+definerRole+" (ALTER FUNCTION ... OWNER TO "+definerRole+")")
	}
	if f.vol != "stable" && f.vol != "volatile" {
		add("volatility", "STABLE or VOLATILE must be set explicitly (IMMUTABLE is not allowed for a definer function)")
	}
	if f.moved {
		add("moved", "renamed or moved to another schema by ALTER; the inventory row cannot follow it")
	}
	if len(f.grantees) == 0 {
		add("grantee", "no named EXECUTE grantee")
	}
	for r := range f.grantees {
		if e != nil && !e.allows(r) {
			add("grantee", "EXECUTE granted to "+r+", inventory allows "+strings.Join(e.Grantees, ", "))
		}
	}
	if e == nil || !e.PRE && e.WSArg == "" {
		for _, p := range f.params {
			if wsName.MatchString(p.name) || p.name == "" && p.typ == "uuid" {
				add("workspace-arg", "takes the workspace as an argument ("+strings.TrimSpace(p.name+" "+p.typ)+"); only PRE functions may, the workspace comes from app.workspace_id")
			}
		}
	}
	return out
}

func badSearchPath(f *fn) string {
	switch sp := f.sp; {
	case !f.hasSP:
		return "no SET search_path"
	case len(sp) == 0 || sp[0] != "pg_catalog":
		return "search_path must start with pg_catalog, found " + strings.Join(sp, ", ")
	}
	for i, p := range f.sp {
		if p == "public" || p == "" || strings.HasPrefix(p, "$") || strings.HasPrefix(p, "<") {
			return "search_path may not contain " + p + " (unsafe or unreadable)"
		}
		if p == "pg_temp" && i != len(f.sp)-1 {
			return "pg_temp must be the last search_path entry"
		}
	}
	return ""
}
