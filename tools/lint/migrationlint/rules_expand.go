package main

import (
	"github.com/manish96170/draqen-api/internal/platform/migrate"
	"github.com/manish96170/draqen-api/internal/platform/migrate/sqlscan"
)

func expand(st sqlscan.Stmt, info Info, f migrate.File, created map[string]bool, add func(sqlscan.Stmt, string, string)) {
	t := st.Toks
	alter := info.Kind == "alter_table" || info.Kind == "alter_other"
	switch {
	case hasWord(t, "drop"):
		add(st, "expand-drop", "DROP is a contract-phase change")
	case alter && hasWord(t, "rename"):
		add(st, "expand-rename", "RENAME breaks the previous release")
	case info.Kind == "truncate":
		add(st, "expand-truncate", "TRUNCATE is refused in expand files")
	case info.Kind == "lock":
		add(st, "expand-lock", "LOCK TABLE is refused in expand files")
	case info.Kind == "create_index" && !info.Concurrently && !created[info.Table]:
		add(st, "expand-plain-index", "an index on a table not created earlier in this file (IF NOT EXISTS proves nothing) must be CREATE INDEX CONCURRENTLY in a `-- +notx` file")
	case info.Kind == "dml" && (word(t, 0) == "update" || word(t, 0) == "delete" || word(t, 0) == "with" && hasWord(t, "update", "delete")) && !hasWord(t, "where"):
		add(st, "expand-unbounded-dml", "UPDATE or DELETE without WHERE belongs to a backfill")
	}
	if info.Kind != "alter_table" {
		return
	}
	if typeChange(t) {
		add(st, "expand-type-change", "changing a column type can narrow it; use expand and contract")
	}
	if seq(t, "set", "not", "null") && !created[info.Table] {
		add(st, "expand-not-null", "SET NOT NULL is a contract-phase change (ci-cd section 7): validate a CHECK (col IS NOT NULL) NOT VALID in expand, then set it in a contract file")
	}
	if seq(t, "add") && hasWord(t, "default") && hasWord(t, volatileDefaults...) {
		add(st, "expand-volatile-default", "a volatile DEFAULT rewrites the table")
	}
	if !created[info.Table] {
		if why := constraintScan(t); why != "" {
			add(st, "expand-constraint", why)
		}
	}
}

// constraintScan refuses ADD CONSTRAINT forms on an existing table that scan it or build an index while holding a lock.
func constraintScan(t []sqlscan.Token) string {
	_, i := qname(t, skipWords(t, 2, "if", "exists", "only"))
	for _, act := range split(t[i:]) {
		if word(act, 0) != "add" {
			continue
		}
		a := act[1:]
		if word(a, 0) == "constraint" {
			a = a[min(2, len(a)):]
		}
		switch word(a, 0) {
		case "foreign", "check":
			if !seq(act, "not", "valid") {
				return "ADD CONSTRAINT on an existing table needs NOT VALID, then a separate VALIDATE CONSTRAINT migration"
			}
		case "unique", "primary", "exclude":
			if !seq(act, "using", "index") {
				return "UNIQUE, PRIMARY KEY or EXCLUDE on an existing table must use a CONCURRENTLY built index (USING INDEX)"
			}
		}
	}
	return ""
}

// typeChange finds an ALTER [COLUMN] x [SET DATA] TYPE action; a column named type after ALTER is also reported (conservative).
func typeChange(t []sqlscan.Token) bool {
	for i, k := range t {
		if k.Is("alter") && i > 0 {
			for j := i + 1; j < len(t) && j < i+6 && !t[j].Is(","); j++ {
				if t[j].Is("type") {
					return true
				}
			}
		}
	}
	return false
}
