package main

import (
	"strings"

	"github.com/manish96170/draqen-api/internal/platform/migrate"
	"github.com/manish96170/draqen-api/internal/platform/migrate/sqlscan"
)

// u66File is the migration that may run `SET LOCAL ROLE draqen_definer` ... `RESET ROLE` and redefine app.set_context after U58: app.set_context
// is owned by draqen_definer, so the migration role (SET-only member, no inherit) can replace its body only as that role (F00-U66, owner approved).
// The exception is bound to the module, the version, the name and the expand phase, not to a timestamp alone (a `.contract.sql` lookalike has the same name).
func u66File(f migrate.File) bool {
	return f.Module == "platform" && f.Version == 20260101000610 && f.Name == "authz_epochs" && f.Phase == migrate.Expand
}

// u85File is the second such migration: it redefines ops.claim_consumer_inbox (owned by draqen_definer since 20260101000520) with the 48 hour
// window (F00-U85, owner decision: retention of 2 days). Bound exactly like u66File.
func u85File(f migrate.File) bool {
	return f.Module == "platform" && f.Version == 20260101000650 && f.Name == "consumer_inbox_window" && f.Phase == migrate.Expand
}

// u119File is the third: it grants SELECT on feature_flags_effective (a view owned by draqen_definer since 20260101000500) to draqen_system, so a worker or
// scheduler reads the instance defaults of the flags without an actor (F00-U119, B52-6, owner approved). Bound like the others.
func u119File(f migrate.File) bool {
	return f.Module == "platform" && f.Version == 20260101000755 && f.Name == "flags_system_read" && f.Phase == migrate.Expand
}

// guardLendFile is the fourth: the file that attaches ops.partition_default_guard to the DEFAULT partitions created after 20260101000820. CREATE TRIGGER needs
// EXECUTE on the function, which only its owner draqen_definer holds, so the owner lends EXECUTE to the migration role (SESSION_USER) and takes it back in two windows
// of exactly one statement each. Bound like the others.
func guardLendFile(f migrate.File) bool {
	late := f.Module == "platform" && f.Version == 20261210020400 && f.Name == "partition_default_guards_late"
	events := f.Module == "issues" && f.Version == 20261210060600 && f.Name == "issue_events" // F04-U50: the owning module attaches the guard to issue_events_default (design note rule H)
	return (late || events || f10Guard(f)) && f.Phase == migrate.Expand
}

// f10Guard lists the files of F10-92 that attach the guard to the DEFAULT partitions of their partitioned tables (design note rule H): the owning module's own file, bound to module, version and name.
func f10Guard(f migrate.File) bool {
	switch f.Module + "/" + f.Name {
	case "planning/planning_events", "dashboards/dashboards", "analytics/rollups", "collab/collab", "kb/kb_feedback_stats":
		return f.Version == 20261210120400 && f.Module == "planning" || f.Version == 20261210120000 && f.Module != "planning" && f.Module != "kb" || f.Version == 20261210120200 && f.Module == "kb"
	}
	return false
}

// f16ResolverFile is the fifth: it redefines email.resolve_email_provider_message (owned by draqen_definer since 20261210130300) so that an id held by several workspaces
// resolves to nothing instead of an arbitrary tenant (F16 follow-up of F14-44). Bound like the others: module, version, name and the expand phase.
func f16ResolverFile(f migrate.File) bool {
	return f.Module == "email" && f.Version == 20261210131100 && f.Name == "provider_message_resolver" && f.Phase == migrate.Expand
}

// kbClaimFile is the sixth: it redefines planning.claim_due_kb_publications (owned by draqen_definer since 20261210120300) so that the scan includes published articles with a scheduled newer
// draft (F13 R-10, unit F13-KB-01). Bound like the others: module, version, name and the expand phase.
const kbClaimComment = "COMMENT ON FUNCTION planning.claim_due_kb_publications(int) IS 'Due scheduled publications, any status (F13 R-10). The publish worker must clear scheduled_publish_at when it publishes: the scan no longer filters on status, so an uncleared article is claimed again.'"

func kbClaimFile(f migrate.File) bool {
	return f.Module == "kb" && f.Version == 20261214120300 && f.Name == "kb_claim_scheduled_drafts" && f.Phase == migrate.Expand
}

// definerWindow is what one listed file may do as draqen_definer: define exactly one function (name and parameter types) and run exactly its two grant statements.
type definerWindow struct {
	fn, sig, full string
	grants        map[string]bool
	exact         map[string]bool // statements compared with the literal case of their tokens
}

func newWindow(fn, sig, full, grantees string) *definerWindow {
	w := &definerWindow{fn: fn, sig: sig, full: full, grants: map[string]bool{}}
	for _, s := range []string{"REVOKE ALL ON FUNCTION " + full + " FROM PUBLIC", "GRANT EXECUTE ON FUNCTION " + full + " TO " + grantees} {
		if r, err := sqlscan.Scan(s); err == nil && len(r.Stmts) == 1 {
			w.grants[texts(r.Stmts[0].Toks)] = true
		}
	}
	return w
}

// withStmt adds one more exact statement the window may run as the definer.
func withStmt(w *definerWindow, s string) *definerWindow {
	if r, err := sqlscan.Scan(s); err == nil && len(r.Stmts) == 1 {
		if w.exact == nil {
			w.exact = map[string]bool{}
		}
		w.exact[rawTexts(r.Stmts[0].Toks)] = true
	}
	return w
}

// rawTexts joins the token texts without lower-casing, so the case of a string literal counts.
func rawTexts(t []sqlscan.Token) string {
	var w []string
	for _, k := range t {
		w = append(w, k.Text)
	}
	return strings.Join(w, " ")
}

func newGrantWindow(stmts ...string) *definerWindow {
	w := &definerWindow{grants: map[string]bool{}}
	for _, s := range stmts {
		if r, err := sqlscan.Scan(s); err == nil && len(r.Stmts) == 1 {
			w.grants[texts(r.Stmts[0].Toks)] = true
		}
	}
	return w
}

// setContextFn is the exact signature of app.set_context; the two statements of its window are the only ones accepted besides its definition.
const setContextFn = "app.set_context(uuid, uuid, text, text, uuid, boolean)"

var (
	setContextWindow       = newWindow("app.set_context", setContextSignature, setContextFn, "draqen_app, draqen_worker")
	providerResolverWindow = newWindow("email.resolve_email_provider_message", "text,text", "email.resolve_email_provider_message(text, text)", "draqen_system")
	kbClaimWindow          = withStmt(newWindow("planning.claim_due_kb_publications", "integer", "planning.claim_due_kb_publications(int)", "draqen_system"), kbClaimComment)
	claimInboxWindow       = newWindow("ops.claim_consumer_inbox", "text,uuid", "ops.claim_consumer_inbox(text, uuid)", "draqen_app")
)

// flagsReadWindow defines no function: its only statement as the definer is the one grant on the view.
var flagsReadWindow = &definerWindow{grants: map[string]bool{"grant select on feature_flags_effective to draqen_system": true}}

// guardLendWindow defines no function: it lends and takes back EXECUTE of the guard trigger function to the migration role, nothing else.
var guardLendWindow = newGrantWindow("GRANT EXECUTE ON FUNCTION ops.partition_default_guard() TO SESSION_USER", "REVOKE EXECUTE ON FUNCTION ops.partition_default_guard() FROM SESSION_USER")

// windowOf returns the definer window of a listed file, or nil.
func windowOf(f migrate.File) *definerWindow {
	switch {
	case u66File(f):
		return setContextWindow
	case u85File(f):
		return claimInboxWindow
	case f16ResolverFile(f):
		return providerResolverWindow
	case kbClaimFile(f):
		return kbClaimWindow
	case u119File(f):
		return flagsReadWindow
	case guardLendFile(f):
		return guardLendWindow
	}
	return nil
}

// creates reports whether t is CREATE [OR REPLACE] FUNCTION <the window's function>(<its parameter types>), not an overload.
func (w *definerWindow) creates(t []sqlscan.Token) bool {
	for i := 1; w.fn != "" && i+1 < len(t); i++ {
		if t[i].Is("function") && t[0].Is("create") {
			n, j := qname(t, i+1)
			return n == w.fn && argTypes(t, j) == w.sig
		}
	}
	return false
}

// texts returns the lower-cased token texts of a statement, so formatting and case do not matter and nothing else can hide in the list.
func texts(t []sqlscan.Token) string {
	var w []string
	for _, k := range t {
		w = append(w, strings.ToLower(k.Text))
	}
	return strings.Join(w, " ")
}

// roleWindow tracks the statements between SET LOCAL ROLE and RESET ROLE of one file.
type roleWindow struct{ open bool }

// isDefinerSwitch reports whether t is exactly SET LOCAL ROLE draqen_definer or RESET ROLE.
func isDefinerSwitch(t []sqlscan.Token) (on, off bool) {
	if len(t) == 4 && t[0].Is("set") && t[1].Is("local") && t[2].Is("role") && t[3].Is("draqen_definer") {
		return true, false
	}
	return false, len(t) == 2 && t[0].Is("reset") && t[1].Is("role")
}

// switchOK checks a role-switching statement: allowed only in a listed file (U66, U85, U119, the late partition guards) and only in the exact forms above.
func (w *roleWindow) switchOK(t []sqlscan.Token, f migrate.File) string {
	on, off := isDefinerSwitch(t)
	switch {
	case windowOf(f) == nil || (!on && !off):
		return "role switching is refused"
	case on && w.open:
		return "SET LOCAL ROLE inside an open role window"
	case off && !w.open:
		return "RESET ROLE without SET LOCAL ROLE"
	}
	w.open = on
	return ""
}

// inside checks a statement that runs while the definer role is active: the definition of the file's one function or its two grant statements, exactly.
func (w *roleWindow) inside(t []sqlscan.Token, info Info, f migrate.File) string {
	if !w.open || info.Kind == "role" {
		return ""
	}
	if dw := windowOf(f); dw != nil && (dw.creates(t) || (info.Kind == "grant" || info.Kind == "revoke") && dw.grants[texts(t)] || info.Kind == "comment" && dw.exact[rawTexts(t)]) {
		return ""
	}
	return "only the definition of the file's one function (app.set_context in U66, ops.claim_consumer_inbox in U85) and its two exact grant statements may run as draqen_definer"
}
