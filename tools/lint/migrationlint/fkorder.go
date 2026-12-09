package main

import (
	"sort"
	"strings"

	"github.com/manish96170/draqen-api/internal/platform/migrate"
)

// fkOrder implements the fk-module-order rule: a foreign key in a file of module C to a table created in module P must have P
// before C in the runner order and inside C's depends closure; platform files may only reference platform tables. A table of
// the same module is exempt, and an unknown target is left to tenant-fk.
func fkOrder(items []item, mods []migrate.Module) []finding {
	pos := map[string]int{}
	for i, m := range mods {
		pos[m.Name] = i
	}
	owner := map[string]string{}
	for _, it := range items {
		for _, st := range it.res.Stmts {
			if info, ok := classify(st); ok && st.Section == "up" && info.Kind == "create_table" {
				owner[info.Table] = it.f.Module
				owner[info.Table[strings.LastIndex(info.Table, ".")+1:]] = it.f.Module
			}
		}
	}
	var out []finding
	closure := map[string]map[string]bool{}
	for _, it := range items {
		c := it.f.Module
		if closure[c] == nil {
			closure[c] = migrate.Closure(mods, c)
		}
		for _, st := range it.res.Stmts {
			info, ok := classify(st)
			if !ok || st.Section != "up" || info.Kind != "create_table" && info.Kind != "alter_table" {
				continue
			}
			ts := newTenants()
			ts.feed(it.rel, st, info)
			for _, ref := range stmtRefs(ts) {
				p, known := owner[ref]
				if !known || p == c {
					continue
				}
				if why := fkOrderWhy(c, p, ref, pos, closure[c]); why != "" {
					out = append(out, finding{it.rel, st.Line, "fk-module-order", why})
				}
			}
		}
	}
	return out
}

func stmtRefs(ts *tenants) []string {
	var refs []string
	for _, tb := range ts.tabs {
		for _, f := range tb.fks {
			refs = append(refs, f.ref)
		}
	}
	sort.Strings(refs)
	return refs
}

func fkOrderWhy(c, p, ref string, pos map[string]int, closure map[string]bool) string {
	switch {
	case c == "platform":
		return "platform file references " + ref + " of module " + p + "; the foreign key belongs in a migration of " + p
	case p == "platform":
		return ""
	case pos[p] > pos[c]:
		return "foreign key to " + ref + " of module " + p + ", which runs after " + c + "; reorder modules.yaml or add the key in a file of " + p
	case !closure[p]:
		return "foreign key to " + ref + " of module " + p + ", which " + c + " does not declare in depends"
	}
	return ""
}
