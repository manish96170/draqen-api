package main

import (
	"strings"

	"github.com/manish96170/draqen-api/internal/platform/migrate"
	"github.com/manish96170/draqen-api/internal/platform/migrate/sqlscan"
)

// u66File is the one migration that may run `SET LOCAL ROLE draqen_definer` ... `RESET ROLE` and redefine app.set_context after U58: app.set_context
// is owned by draqen_definer, so the migration role (SET-only member, no inherit) can replace its body only as that role (F00-U66, owner approved).
// The exception is bound to the module, the version, the name and the expand phase, not to a timestamp alone (a `.contract.sql` lookalike has the same name).
func u66File(f migrate.File) bool {
	return f.Module == "platform" && f.Version == 20260101000610 && f.Name == "authz_epochs" && f.Phase == migrate.Expand
}

// setContextSig is the exact signature of the function; the two statements below are the only ones the definer window accepts besides its definition.
const setContextFn = "app.set_context(uuid, uuid, text, text, uuid, boolean)"

var windowGrants = []string{
	"REVOKE ALL ON FUNCTION " + setContextFn + " FROM PUBLIC",
	"GRANT EXECUTE ON FUNCTION " + setContextFn + " TO draqen_app, draqen_worker",
}

// texts returns the lower-cased token texts of a statement, so formatting and case do not matter and nothing else can hide in the list.
func texts(t []sqlscan.Token) string {
	var w []string
	for _, k := range t {
		w = append(w, strings.ToLower(k.Text))
	}
	return strings.Join(w, " ")
}

var windowGrantTexts = func() map[string]bool {
	m := map[string]bool{}
	for _, s := range windowGrants {
		if r, err := sqlscan.Scan(s); err == nil && len(r.Stmts) == 1 {
			m[texts(r.Stmts[0].Toks)] = true
		}
	}
	return m
}()

// roleWindow tracks the statements between SET LOCAL ROLE and RESET ROLE of one file.
type roleWindow struct{ open bool }

// isDefinerSwitch reports whether t is exactly SET LOCAL ROLE draqen_definer or RESET ROLE.
func isDefinerSwitch(t []sqlscan.Token) (on, off bool) {
	if len(t) == 4 && t[0].Is("set") && t[1].Is("local") && t[2].Is("role") && t[3].Is("draqen_definer") {
		return true, false
	}
	return false, len(t) == 2 && t[0].Is("reset") && t[1].Is("role")
}

// switchOK checks a role-switching statement: allowed only in the U66 file and only in the exact forms above.
func (w *roleWindow) switchOK(t []sqlscan.Token, f migrate.File) string {
	on, off := isDefinerSwitch(t)
	switch {
	case !u66File(f) || (!on && !off):
		return "role switching is refused"
	case on && w.open:
		return "SET LOCAL ROLE inside an open role window"
	case off && !w.open:
		return "RESET ROLE without SET LOCAL ROLE"
	}
	w.open = on
	return ""
}

// inside checks a statement that runs while the definer role is active: the definition of app.set_context or one of the two grant statements, exactly.
func (w *roleWindow) inside(t []sqlscan.Token, info Info, f migrate.File) string {
	if !w.open || info.Kind == "role" {
		return ""
	}
	if createsSetContext(t, f) || (info.Kind == "grant" || info.Kind == "revoke") && windowGrantTexts[texts(t)] {
		return ""
	}
	return "only the definition of app.set_context and its two exact grant statements may run as draqen_definer"
}
