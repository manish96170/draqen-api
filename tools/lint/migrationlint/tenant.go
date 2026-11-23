package main

import (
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
	ws, rls, force       bool
	pols                 map[string]policy
	partitioned          bool
	keys                 [][]string
	partCols             []string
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
		if i >= len(t) || t[i].Text != "(" || seq(t, "inherits") {
			tb.unknownCols = true
			return
		}
		body, after := parens(t, i)
		for _, el := range split(body) {
			ts.element(tb, el)
		}
		if tb.partitioned = seq(t[after:], "partition", "by"); tb.partitioned {
			cols, _ := parens(t, skipTo(t, after, "range"))
			tb.partCols = names(cols)
		}
	case "alter_table":
		tb := ts.get(info.Table, file, st.Line)
		_, i := qname(t, skipWords(t, 2, "if", "exists", "only"))
		for _, act := range split(t[i:]) {
			ts.action(tb, act)
		}
	case "create_index":
		if tb := ts.get(info.Table, file, st.Line); seq(t, "unique", "index") && !hasWord(t, "where") {
			tb.keys = append(tb.keys, names(indexCols(t)))
		}
	case "create_policy":
		tb := ts.get(info.Table, file, st.Line)
		if p, _ := parsePolicy(t); p.name != "" {
			if tb.pols == nil {
				tb.pols = map[string]policy{}
			}
			tb.pols[p.name] = p
		}
	case "drop":
		if seq(t, "drop", "policy") {
			name, i := qname(t, skipWords(t, 2, "policy", "if", "exists"))
			if tbl, _ := qname(t, i+1); word(t, i) == "on" {
				delete(ts.get(tbl, file, st.Line).pols, name)
			}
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
		tb.keys = append(tb.keys, names(body))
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
