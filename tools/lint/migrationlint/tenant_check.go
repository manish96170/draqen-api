package main

import (
	"sort"
	"strings"
)

func (tb *table) tenantPolicy() (ok bool, bad string) {
	names := make([]string, 0, len(tb.pols))
	for n := range tb.pols {
		names = append(names, n)
	}
	sort.Strings(names)
	for _, n := range names {
		switch p := tb.pols[n]; {
		case p.canonical():
			ok = true
		case !p.scoped():
			bad = n
		}
	}
	return ok, bad
}

// fkOK: the key has the same number of columns on both sides and workspace_id sits at the same position in both.
func (f fk) fkOK() bool {
	if len(f.cols) != len(f.refCols) || len(f.cols) < 2 {
		return false
	}
	for i, c := range f.cols {
		if c == "workspace_id" && f.refCols[i] == "workspace_id" {
			return true
		}
	}
	return false
}

func (ts *tenants) finish() []finding {
	var out []finding
	keys := make([]string, 0, len(ts.tabs))
	for k := range ts.tabs {
		keys = append(keys, k)
	}
	sort.Strings(keys)
	for _, name := range keys {
		tb := ts.tabs[name]
		bad := func(rule, msg string) {
			out = append(out, finding{tb.file, tb.line, rule, "table " + name + ": " + msg})
		}
		if tb.unknownCols {
			bad("tenant-unknown", "CREATE TABLE ... LIKE, AS, INHERITS or OF hides the columns; list them so workspace_id can be checked")
		}
		if tb.partitioned && !ts.registered[name] && !ts.registered[name[strings.LastIndex(name, ".")+1:]] {
			bad("partition-registry", "partitioned table is not registered by an INSERT INTO partition_registry")
		}
		if !tb.ws || tb.isChild {
			continue
		}
		polOK, polBad := tb.tenantPolicy()
		for _, c := range []struct {
			ok         bool
			rule, text string
		}{{tb.rls, "tenant-rls", "ENABLE ROW LEVEL SECURITY is missing"}, {tb.force, "tenant-force", "FORCE ROW LEVEL SECURITY is missing"},
			{polOK, "tenant-policy", "no policy of the DEC-1 form `workspace_id = nullif(current_setting('app.workspace_id', true), '')::uuid` for all commands"},
			{polBad == "", "tenant-policy-form", "policy " + polBad + " applies to the app role with another expression; scope it TO a named role or use the DEC-1 form"},
			{tb.hasTenantKey(), "tenant-unique", "UNIQUE (workspace_id, id) is missing (exactly those two columns, plus the partition key on a partitioned table)"}} {
			if !c.ok {
				bad(c.rule, c.text)
			}
		}
		for _, f := range tb.fks {
			target := ts.tabs[f.ref]
			switch {
			case len(f.cols) == 1 && f.cols[0] == "workspace_id" && (target == nil || !target.ws):
			case target == nil:
				bad("tenant-fk", "foreign key to unknown table "+f.ref)
			case target.ws && !f.fkOK():
				bad("tenant-fk", "foreign key to tenant table "+f.ref+" must list the referenced columns and map workspace_id to workspace_id at the same position")
			}
		}
	}
	return out
}
