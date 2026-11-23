package main

import "strings"

// apiScope derives the minimum API key scope of an atom (data-model 01 3.15 api_scope). The catalogue has no such column, so the
// scope fails closed: an explicit reviewed entry in scopeOverride wins; otherwise a security-audited atom, an instance atom, a
// sensitive verb or an unlisted action is admin. Only a recognised read or write action on a non-security atom gets a lower scope.
// Walking from the last segment backwards, the first segment found in a table decides (qualifiers such as internal are skipped).
func apiScope(a Atom) string {
	if s, ok := scopeOverride[a.ID]; ok {
		return s
	}
	seg := strings.Split(a.ID, ".")
	if seg[0] == "instance" || a.Instance {
		return "admin"
	}
	for i := len(seg) - 1; i >= 1; i-- {
		if s, ok := actionScope[seg[i]]; ok {
			if s != "read" && a.Audit == "security" {
				return "admin"
			}
			return s
		}
	}
	return "admin"
}

// scopeOverride is the explicit, owner-reviewed scope of an atom whose derived scope would be wrong (OWNER REVIEW REQUIRED before
// changing). Personal baseline actions and search are not administration.
var scopeOverride = map[string]string{
	"me.drafts.manage": "write", "me.favorites.manage": "write", "me.notifications.manage": "write", "me.sessions.manage": "write",
	"search.use": "read", "search.attachments": "read", "search.semantic": "read", "view.public_snapshot": "admin",
	"export.customer_data": "admin", "export.workspace": "admin",
}

var actionScope = func() map[string]string {
	m := map[string]string{}
	for scope, verbs := range map[string]string{
		"read": "read view view_all query explain history download audit health",
		"write": "edit create use update export share restore assign review request merge test set run invite import " +
			"enable change archive verify subscribe resolve link unlink comment react post pin move move_team reparent reopen " +
			"respond reply reply_preview suggest transition triage upload convert complete claim cosign apply mark draft duplicate " +
			"redeliver recalculate rebuild reindex detect backfill cleanup author assign_others bulk_update on_behalf " +
			"presence preferences prefs favorites live compat",
		"admin": "manage delete purge grant revoke rotate transfer provision migrate suspend ban unban rollback bypass_gates bypass_grant " +
			"override publish approve lock raise import_export authorize runas killswitch remove",
	} {
		for _, v := range strings.Fields(verbs) {
			m[v] = scope
		}
	}
	return m
}()

// defaultGates are the setting gates the engine must see (01 3.15; addenda 06:58). A listed atom whose catalogue row lacks the gate fails
// generation, so an omission can never become an ungated grant.
var defaultGates = map[string]string{"rule.manage.team": "rules.leads_can_manage"}

var requiredGates = defaultGates

// defaultProtected are the lockout-critical atoms (01 3.15 is_protected, F02 RULE-28). The catalogue has no such column; a listed atom
// that is missing from the catalogue fails generation, so a rename cannot silently unprotect it.
var defaultProtected = []string{"billing.manage", "member.owner.manage", "role.manage", "role.publish", "security_policy.manage"}

var protectedIDs = defaultProtected
