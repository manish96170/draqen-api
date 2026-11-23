package main

import (
	"sort"
	"strings"

	"github.com/manish96170/draqen-api/internal/platform/migrate/sqlscan"
)

type fk struct {
	cols, refCols []string
	ref           string
}

type table struct {
	file                 string
	line                 int
	ws, rls, force, pol  bool
	uniq, partitioned    bool
	unknownCols, isChild bool
	fks                  []fk
}

// tenants tracks tables with a workspace_id column across all files in plan order (F00 RULE-21, data-model conventions).
type tenants struct {
	tabs       map[string]*table
	registered map[string]bool
}

func newTenants() *tenants { return &tenants{tabs: map[string]*table{}, registered: map[string]bool{}} }

func (ts *tenants) get(name, file string, line int) *table {
	if ts.tabs[name] == nil {
		ts.tabs[name] = &table{file: file, line: line}
	}
	return ts.tabs[name]
}

func (ts *tenants) feed(file string, st sqlscan.Stmt, info Info) {
	t := st.Toks
	switch info.Kind {
	case "create_table":
		tb := ts.get(info.Table, file, st.Line)
		_, i := qname(t, skipWords(t, 2, "if", "not", "exists", "temp", "temporary", "unlogged", "global", "local"))
		if seq(t, "partition", "of") {
			tb.isChild = true
			return
		}
		body, after := parens(t, i)
		for _, el := range split(body) {
			ts.element(tb, el)
		}
		tb.partitioned = seq(t[after:], "partition", "by")
	case "alter_table":
		tb := ts.get(info.Table, file, st.Line)
		_, i := qname(t, skipWords(t, 2, "if", "exists", "only"))
		for _, act := range split(t[i:]) {
			ts.action(tb, act)
		}
	case "create_index":
		if tb := ts.get(info.Table, file, st.Line); seq(t, "unique", "index") && !hasWord(t, "where") {
			tb.uniq = tb.uniq || hasKey(names(indexCols(t)))
		}
	case "create_policy":
		if hasWord(t, "workspace_id") {
			ts.get(info.Table, file, st.Line).pol = true
		}
	case "dml":
		if n, _ := qname(t, 2); seq(t, "insert", "into") && strings.HasSuffix(n, "partition_registry") {
			for _, k := range t {
				if k.Kind == sqlscan.String {
					ts.registered[strings.ToLower(k.Text)] = true
				}
			}
		}
	}
}

// element reads one column or table-constraint definition (the part after ADD in an ALTER).
func (ts *tenants) element(tb *table, el []sqlscan.Token) {
	i := 0
	if word(el, 0) == "constraint" {
		i = 2
	}
	if len(el) <= i {
		return
	}
	switch word(el, i) {
	case "like":
		tb.unknownCols = true
	case "unique", "primary":
		body, _ := parens(el, i)
		tb.uniq = tb.uniq || hasKey(names(body))
	case "foreign":
		cols, j := parens(el, i)
		tb.fks = append(tb.fks, readRef(el, skipTo(el, j, "references"), names(cols)))
	case "check", "exclude":
	default:
		if el[0].Text == "workspace_id" {
			tb.ws = true
		}
		if j := skipTo(el, 1, "references"); j < len(el) {
			tb.fks = append(tb.fks, readRef(el, j, []string{el[0].Text}))
		}
	}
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
			bad("tenant-unknown", "CREATE TABLE ... LIKE hides the columns; list them so workspace_id can be checked")
		}
		if tb.partitioned && !ts.registered[name] && !ts.registered[name[strings.LastIndex(name, ".")+1:]] {
			bad("partition-registry", "partitioned table is not registered by an INSERT INTO partition_registry")
		}
		if !tb.ws || tb.isChild {
			continue
		}
		for _, c := range []struct {
			ok         bool
			rule, text string
		}{{tb.rls, "tenant-rls", "ENABLE ROW LEVEL SECURITY is missing"}, {tb.force, "tenant-force", "FORCE ROW LEVEL SECURITY is missing"},
			{tb.pol, "tenant-policy", "no CREATE POLICY mentions workspace_id"}, {tb.uniq, "tenant-unique", "UNIQUE (workspace_id, id) is missing"}} {
			if !c.ok {
				bad(c.rule, c.text)
			}
		}
		for _, f := range tb.fks {
			target := ts.tabs[f.ref]
			switch {
			case len(f.cols) == 1 && f.cols[0] == "workspace_id":
			case target == nil:
				bad("tenant-fk", "foreign key to unknown table "+f.ref)
			case target.ws && !(contains(f.cols, "workspace_id") && contains(f.refCols, "workspace_id")):
				bad("tenant-fk", "foreign key to tenant table "+f.ref+" must be composite (workspace_id, ...)")
			}
		}
	}
	return out
}
