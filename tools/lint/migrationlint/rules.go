package main

import (
	"fmt"
	"strings"

	"github.com/manish96170/draqen-api/internal/platform/migrate"
	"github.com/manish96170/draqen-api/internal/platform/migrate/sqlscan"
)

type finding struct {
	File string
	Line int
	Rule string
	Msg  string
}

func (f finding) String() string { return fmt.Sprintf("%s:%d: %s: %s", f.File, f.Line, f.Rule, f.Msg) }

var unsafeCalls = []string{"set_config", "pg_terminate_backend", "pg_cancel_backend", "pg_reload_conf", "dblink_exec", "dblink", "lo_import", "lo_export", "pg_read_file", "pg_read_binary_file", "pg_ls_dir"}
var volatileDefaults = []string{"random", "clock_timestamp", "timeofday", "gen_random_uuid", "uuid_generate_v4", "uuidv7", "nextval"}
var roleDanger = []string{"superuser", "bypassrls", "createrole", "replication"}

// checkStmts applies the rules of F00 RULE-21 and ci-cd section 7 to one file. created lists tables created earlier in the same file.
func checkStmts(rel string, f migrate.File, res sqlscan.Result, known map[migrate.Dep]bool) []finding {
	var out []finding
	add := func(st sqlscan.Stmt, rule, msg string) { out = append(out, finding{rel, st.Line, rule, msg}) }
	created := map[string]bool{}
	for _, st := range res.Stmts {
		info, ok := classify(st)
		if !ok {
			add(st, "unclassified", "cannot classify the statement ("+head(st)+"); unsupported statements are refused")
			continue
		}
		global(st, info, f, add)
		if st.Section != "up" {
			continue
		}
		if info.Kind == "create_table" {
			created[info.Table] = true
		}
		if f.Phase == migrate.Expand {
			expand(st, info, f, created, known, add)
		}
	}
	return out
}

func head(st sqlscan.Stmt) string {
	var w []string
	for i, t := range st.Toks {
		if i == 3 {
			break
		}
		w = append(w, t.Text)
	}
	return strings.Join(w, " ")
}

func global(st sqlscan.Stmt, info Info, f migrate.File, add func(sqlscan.Stmt, string, string)) {
	t := st.Toks
	switch {
	case info.Kind == "txn":
		add(st, "tx-control", "transaction control belongs to the runner")
	case info.Kind == "role" && (word(t, 0) == "set" || hasWord(t, roleDanger...)):
		add(st, "role-privilege", "role switching and SUPERUSER, BYPASSRLS, CREATEROLE or REPLICATION roles are refused")
	case info.Kind == "grant" && !hasWord(t, "on"):
		add(st, "grant-role", "role membership grants are refused")
	case info.Kind == "alter_table" && (seq(t, "disable", "row", "level", "security") || seq(t, "no", "force", "row", "level", "security")):
		add(st, "rls-disable", "RLS must stay enabled and forced")
	}
	if hasWord(t, unsafeCalls...) {
		add(st, "unsafe-call", "server-side file, connection or setting functions are refused")
	}
	conc := hasWord(t, "concurrently")
	switch {
	case conc && !f.NoTx:
		add(st, "concurrently-in-tx", "CONCURRENTLY needs a `-- +notx` file")
	case f.NoTx && st.Section == "up" && !(conc && (info.Kind == "create_index" || info.Kind == "drop")):
		add(st, "notx-content", "a `-- +notx` file may only create or drop indexes CONCURRENTLY")
	}
}

func expand(st sqlscan.Stmt, info Info, f migrate.File, created map[string]bool, known map[migrate.Dep]bool, add func(sqlscan.Stmt, string, string)) {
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
		add(st, "expand-plain-index", "an index on an existing table must be CREATE INDEX CONCURRENTLY in a `-- +notx` file")
	case info.Kind == "dml" && (word(t, 0) == "update" || word(t, 0) == "delete" || word(t, 0) == "with" && hasWord(t, "update", "delete")) && !hasWord(t, "where"):
		add(st, "expand-unbounded-dml", "UPDATE or DELETE without WHERE belongs to a backfill")
	}
	if info.Kind != "alter_table" {
		return
	}
	if typeChange(t) {
		add(st, "expand-type-change", "changing a column type can narrow it; use expand and contract")
	}
	if seq(t, "set", "not", "null") && !backfilled(f, known) {
		add(st, "expand-not-null", "SET NOT NULL needs `-- +backfilled: module@version` naming an earlier backfill file")
	}
	if seq(t, "add") && hasWord(t, "default") && hasWord(t, volatileDefaults...) {
		add(st, "expand-volatile-default", "a volatile DEFAULT rewrites the table")
	}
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

func backfilled(f migrate.File, known map[migrate.Dep]bool) bool {
	m, v, ok := strings.Cut(f.Backfilled, "@")
	var ver int64
	if _, err := fmt.Sscanf(v, "%d", &ver); err != nil || !ok {
		return false
	}
	return known[migrate.Dep{Module: m, Version: ver}] && ver < f.Version
}
