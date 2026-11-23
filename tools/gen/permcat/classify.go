package main

import "strings"

// apiScope derives the minimum API key scope of an atom (data-model 01 3.15 api_scope). The catalogue has no such column, so the
// generator derives it from the action segment: walking from the last segment backwards, the first segment found in a table decides
// (qualifiers such as internal, any or customer are skipped). An atom with no listed action is refused (fail closed).
func apiScope(id string) (string, bool) {
	if s, ok := scopeOverride[id]; ok {
		return s, true
	}
	seg := strings.Split(id, ".")
	if seg[0] == "instance" {
		return "admin", true
	}
	for i := len(seg) - 1; i >= 1; i-- {
		if s, ok := actionScope[seg[i]]; ok {
			return s, true
		}
	}
	return "", false
}

// scopeOverride lists the atoms whose last segments name no action.
var scopeOverride = map[string]string{
	"export.customer_data": "admin", "export.workspace": "admin", "search.attachments": "read", "search.semantic": "read",
	"view.public_snapshot": "write",
}

var actionScope = func() map[string]string {
	m := map[string]string{}
	for scope, verbs := range map[string]string{
		"read": "read view view_all query explain history download audit health",
		"write": "edit create use update export share restore publish assign review override request merge test set run lock invite import " +
			"enable change archive verify subscribe resolve link unlink approve comment react post pin move move_team reparent reopen " +
			"respond reply reply_preview suggest transition triage upload convert complete claim cosign apply mark draft duplicate " +
			"redeliver recalculate rebuild reindex detect backfill cleanup raise author assign_others bulk_update on_behalf import_export " +
			"presence preferences prefs favorites live compat",
		"admin": "manage delete purge grant revoke rotate transfer provision migrate suspend ban unban rollback bypass_gates bypass_grant " +
			"authorize runas killswitch remove",
	} {
		for _, v := range strings.Fields(verbs) {
			m[v] = scope
		}
	}
	return m
}()

// defaultProtected are the lockout-critical atoms (01 3.15 is_protected, F02 RULE-28). The catalogue has no such column; a listed atom
// that is missing from the catalogue fails generation, so a rename cannot silently unprotect it.
var defaultProtected = []string{"billing.manage", "member.owner.manage", "role.manage", "role.publish", "security_policy.manage"}

var protectedIDs = defaultProtected
