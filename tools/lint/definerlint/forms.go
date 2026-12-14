package main

import (
	"fmt"
	"strings"

	"github.com/manish96170/draqen-api/internal/platform/migrate/sqlscan"
)

// The lint accepts only statement forms it understands; any other statement is a tool error (exit 2) with the statement quoted. A form
// is recognised when the lint either models what it does to the security state (functions, tables, partitions, grants) or knows it cannot
// change it (indexes, policies, comments, inserts). This list is the whole trust boundary of the text-based scanner.

// allowedStmts are reviewed exceptions: exact statements that run code, with owner and reason.
var allowedStmts = []struct{ sql, owner, reason string }{
	{"SELECT ops.check_roles()", "F00-U35 (migration 500)", "role-graph self check; its body is a recognised function of this tree"},
	{"UPDATE kb_categories c SET path = c.path || '~' || substr(c.id::text, 1, 8) WHERE c.deleted_at IS NULL AND EXISTS (SELECT 1 FROM kb_categories o WHERE o.workspace_id = c.workspace_id AND o.language = c.language AND o.path = c.path AND o.deleted_at IS NULL AND (o.created_at, o.id) < (c.created_at, c.id))", "F13-KB-01 (kb 20261214120000)", "one-off disambiguation of duplicate live category paths before the unique path index; plain UPDATE, builtins only, no definer function"},
	{"SELECT ops.check_roles(true)", "F00-U35 (migrations 500 and 520)", "the same check at the end of the roles and limiter-grants migrations"},
}

// allowedCreates are reviewed CREATE statements of kinds the lint does not model: the two extensions the identity base migration needs (F02-48). Both are trusted
// contrib extensions of PostgreSQL 16 that define no SECURITY DEFINER function, so they cannot change the security state this lint guards.
var allowedCreates = []struct{ sql, owner, reason string }{
	{"CREATE EXTENSION IF NOT EXISTS citext", "F02-48 (identity 20261210040000)", "citext columns of users, workspaces, teams, invitations and domain rules; no definer function"},
	{"CREATE EXTENSION IF NOT EXISTS btree_gist", "F10-92 (planning 20261210120000, cycles 20261210120000), F14-44 (sla 20261210130000)", "gist exclusion constraint that forbids overlapping cycles of a team; trusted contrib extension, no definer function"},
	{"CREATE EXTENSION IF NOT EXISTS pg_trgm", "F02-48 (identity 20261210040000)", "gin trigram indexes of the people pickers; no definer function"},
}

// The role window of the authz-epoch migration: the only role switch the lint accepts. Functions created inside it are owned by the
// definer role; the window ends at RESET ROLE or at the end of the file (SET LOCAL ends with the transaction).
func isDefinerWindow(src string) bool {
	return strings.EqualFold(norm(src), "SET LOCAL ROLE "+definerRole)
}

func isRoleReset(src string) bool { return strings.EqualFold(norm(src), "RESET ROLE") }

func norm(s string) string { return strings.Join(strings.Fields(s), " ") }

func quote(s string) string {
	if s = norm(s); len(s) > 100 {
		s = s[:100] + "..."
	}
	return s
}

func oneOf(w string, ws ...string) bool {
	for _, x := range ws {
		if w == x {
			return true
		}
	}
	return false
}

// checkForm returns an error for a statement that is not one of the recognised forms.
func checkForm(rel string, st sqlscan.Stmt) error {
	t := st.Toks
	ok := false
	for _, k := range t {
		if (k.Kind == sqlscan.Word || k.Kind == sqlscan.Ident) && k.Text == "set_config" {
			return fmt.Errorf("%s:%d: set_config in a statement can change name resolution while the migration runs and cannot be analysed (%q)", rel, st.Line, quote(st.Src))
		}
	}
	switch word(t, 0) {
	case "create":
		ok = createForm(t)
		for _, a := range allowedCreates {
			ok = ok || norm(st.Src) == a.sql
		}
	case "alter":
		ok = alterForm(t)
	case "drop":
		ok = oneOf(word(t, 1), "table", "function", "procedure", "routine", "policy", "index", "view", "trigger")
	case "grant", "revoke":
		ok = grantForm(t)
	case "insert":
		ok = word(t, 1) == "into"
	case "comment":
		ok = word(t, 1) == "on"
	case "reset":
		ok = isRoleReset(st.Src)
	case "set":
		ok = isDefinerWindow(st.Src) || word(t, 1) == "search_path" || oneOf(word(t, 1), "session", "local") && word(t, 2) == "search_path"
	case "select", "update":
		for _, a := range allowedStmts {
			ok = ok || norm(st.Src) == a.sql
		}
	}
	if !ok {
		return fmt.Errorf("%s:%d: statement form not recognised by definerlint (%q); use a recognised form or add a reviewed row to allowedStmts", rel, st.Line, quote(st.Src))
	}
	return nil
}

func createForm(t tokens) bool {
	i := 1
	if seq(t[:min(len(t), 3)], "create", "or", "replace") {
		i = 3
	}
	switch w := word(t, i); {
	case oneOf(w, "function", "procedure", "table", "index", "policy", "schema", "trigger", "view"):
		return true
	case w == "constraint":
		return word(t, i+1) == "trigger"
	case oneOf(w, "unlogged", "temp", "temporary"):
		return word(t, i+1) == "table"
	case w == "unique":
		return word(t, i+1) == "index"
	}
	return false
}

func alterForm(t tokens) bool {
	switch word(t, 1) {
	case "function", "procedure", "routine", "view":
		return true
	case "table":
		_, j := qname(t, skipOpts(t, 2))
		for depth, start, i := 0, j, j; i <= len(t); i++ {
			switch {
			case i < len(t) && isPunct(t, i, "("):
				depth++
			case i < len(t) && isPunct(t, i, ")"):
				depth--
			case i == len(t) || depth == 0 && isPunct(t, i, ","):
				if i == start || !oneOf(word(t, start), "enable", "disable", "force", "no", "attach", "detach", "rename", "set", "add", "alter", "drop", "validate", "owner") {
					return false
				}
				if word(t, start) == "no" && word(t, start+1) != "force" {
					return false
				}
				start = i + 1
			}
		}
		return true
	}
	return false
}

func grantForm(t tokens) bool {
	on := onIndex(t)
	if on < 0 {
		return false // role membership
	}
	if word(t, 0) == "grant" && (seq(t, "with", "grant", "option") || has(t, "granted")) {
		return false // a delegable grant lets the grantee widen access; the model records no grant option
	}
	switch w := word(t, on+1); {
	case oneOf(w, "table", "function", "procedure", "routine", "schema", "sequence"):
		return true
	case w == "all":
		return oneOf(word(t, on+2), "tables", "functions", "procedures", "routines", "sequences") && seq(t[on+3:min(len(t), on+5)], "in", "schema")
	}
	return !oneOf(word(t, on+1), "database", "type", "domain", "language", "foreign", "tablespace", "large", "parameter", "")
}
