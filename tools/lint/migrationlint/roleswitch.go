package main

import (
	"github.com/manish96170/draqen-api/internal/platform/migrate"
	"github.com/manish96170/draqen-api/internal/platform/migrate/sqlscan"
)

// roleSwitchVersions are the migration versions that may run `SET LOCAL ROLE draqen_definer` ... `RESET ROLE`: app.set_context is owned by
// draqen_definer after 20260101000500, so the migration role (SET-only member, no inherit) can replace its body only as that role (F00-U66,
// owner approved). Everywhere else role switching stays refused. Inside the window the only statements are the definition of app.set_context and
// the grants on it (the definer owns the function, so the REVOKE and GRANT of the grant block must run as the definer too).
var roleSwitchVersions = map[int64]bool{20260101000610: true}

// roleWindow tracks the statements between SET LOCAL ROLE and RESET ROLE of one file.
type roleWindow struct{ open bool }

// isDefinerSwitch reports whether t is exactly SET LOCAL ROLE draqen_definer or RESET ROLE.
func isDefinerSwitch(t []sqlscan.Token) (on, off bool) {
	if len(t) == 4 && t[0].Is("set") && t[1].Is("local") && t[2].Is("role") && t[3].Is("draqen_definer") {
		return true, false
	}
	return false, len(t) == 2 && t[0].Is("reset") && t[1].Is("role")
}

// switchOK checks a role-switching statement: allowed only in a listed file and only in the exact forms above.
func (w *roleWindow) switchOK(t []sqlscan.Token, f migrate.File) string {
	on, off := isDefinerSwitch(t)
	switch {
	case !roleSwitchVersions[int64(f.Version)] || !(on || off):
		return "role switching is refused"
	case on && w.open:
		return "SET LOCAL ROLE inside an open role window"
	case off && !w.open:
		return "RESET ROLE without SET LOCAL ROLE"
	}
	w.open = on
	return ""
}

// inside checks a statement that runs while the definer role is active.
func (w *roleWindow) inside(t []sqlscan.Token, info Info, f migrate.File) string {
	if !w.open || info.Kind == "role" {
		return ""
	}
	if createsSetContext(t, f) || (info.Kind == "grant" || info.Kind == "revoke") && hasName(t, "set_context") {
		return ""
	}
	return "only the definition of app.set_context and its grants may run as draqen_definer"
}
