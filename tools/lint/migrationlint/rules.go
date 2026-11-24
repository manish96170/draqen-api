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

// checkStmts applies the rules of F00 RULE-21 and ci-cd section 7 to one file. defined lists the functions the tree creates.
func checkStmts(rel string, f migrate.File, res sqlscan.Result, defined map[string]bool) []finding {
	var out []finding
	add := func(st sqlscan.Stmt, rule, msg string) { out = append(out, finding{rel, st.Line, rule, msg}) }
	created := map[string]bool{}
	var made []sqlscan.Stmt
	var granted []sqlscan.Stmt
	for _, st := range res.Stmts {
		info, ok := classify(st)
		if !ok {
			add(st, "unclassified", "cannot classify the statement ("+head(st)+"); unsupported statements are refused")
			continue
		}
		global(st, info, f, longRunning(res), defined, add)
		if st.Section != "up" {
			continue
		}
		if info.Kind == "create_table" && !info.IfNotExists {
			created[info.Table] = true
		}
		if info.Kind == "create_table" {
			made = append(made, st)
		}
		if info.Kind == "grant" || info.Kind == "revoke" {
			granted = append(granted, st)
		}
		if f.Phase == migrate.Expand {
			expand(st, info, f, created, add)
		}
	}
	return append(out, grantBlock(rel, f, made, granted)...)
}

// grantBlockAfter is the roles migration (F00-U58): every later migration states the privileges of the tables it creates itself. There is no
// ALTER DEFAULT PRIVILEGES (it classifies as unclassified and is refused), so a table without a GRANT or REVOKE statement naming it in the same
// file would silently have no runtime grant, or whatever an earlier default gave it.
const grantBlockAfter = 20260101000500

// requireGrantBlock is switched on by the command (main); the unit tests of the other rules use throw-away trees without grants.
var requireGrantBlock = false

func grantBlock(rel string, f migrate.File, made, granted []sqlscan.Stmt) []finding {
	if !requireGrantBlock || f.Version <= grantBlockAfter {
		return nil
	}
	var out []finding
	for _, st := range made {
		info, _ := classify(st)
		short := info.Table[strings.LastIndex(info.Table, ".")+1:]
		found := false
		for _, g := range granted {
			found = found || hasName(g.Toks, strings.ToLower(short))
		}
		if !found {
			out = append(out, finding{rel, st.Line, "grant-block", "table " + info.Table + " has no GRANT or REVOKE statement naming it in this file (explicit grant block per migration)"})
		}
	}
	return out
}

func longRunning(res sqlscan.Result) bool {
	for _, m := range res.Markers {
		if m.Key == "long-running" && strings.TrimSpace(m.Val) != "" {
			return true
		}
	}
	return false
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

func hasName(t []sqlscan.Token, names ...string) bool {
	for _, k := range t {
		if isName(k) && inList(names, strings.ToLower(k.Text)) {
			return true
		}
	}
	return false
}

func global(st sqlscan.Stmt, info Info, f migrate.File, long bool, defined map[string]bool, add func(sqlscan.Stmt, string, string)) {
	t := st.Toks
	var why string
	switch {
	case info.Kind == "txn":
		add(st, "tx-control", "transaction control belongs to the runner")
	case info.Kind == "role" && word(t, 0) == "set":
		add(st, "role-privilege", "role switching is refused")
	case info.Kind == "role":
		if why = checkRole(t); why != "" {
			add(st, "role-privilege", why)
		}
	case info.Kind == "grant" && !hasWord(t, "on"):
		if why = checkRoleGrant(t); why != "" {
			add(st, "grant-role", why)
		}
	case info.Kind == "set":
		if why = badTimeout(t, f, long); why != "" {
			add(st, "timeout", why)
		}
	case info.Kind == "alter_table" && (seq(t, "disable", "row", "level", "security") || seq(t, "no", "force", "row", "level", "security")):
		add(st, "rls-disable", "RLS must stay enabled and forced")
	case info.Kind == "alter_other" && info.Obj == "policy":
		add(st, "policy-alter", "ALTER POLICY is refused; drop and create the policy so the tenant predicate is checked")
	case info.Kind == "create_other" && (info.Obj == "function" || info.Obj == "procedure"):
		if why = badBody(t); why != "" {
			add(st, "function-body", why+"; function bodies are analysed fail-closed")
		}
	case info.Kind == "dml" || info.Kind == "create_index":
		if c := unknownCall(t, defined); c != "" {
			add(st, "unknown-call", "call to "+c+" is neither a safe builtin nor defined by a migration")
		}
	}
	if hasName(t, unsafeCalls...) {
		add(st, "unsafe-call", "server-side file, connection or setting functions are refused")
	}
	conc := hasWord(t, "concurrently")
	switch {
	case conc && !f.NoTx:
		add(st, "concurrently-in-tx", "CONCURRENTLY needs a `-- +notx` file")
	case f.NoTx && st.Section == "up" && !(conc && (info.Kind == "create_index" || info.Kind == "drop") || info.Kind == "set"):
		add(st, "notx-content", "a `-- +notx` file may only create or drop indexes CONCURRENTLY")
	}
}
