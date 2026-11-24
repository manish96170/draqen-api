//go:build dbtest

package security

import "strings"

// Every list below is fail closed: an entry needs a nonblank reason, and anything not listed fails the run. A new entry is a security
// review decision (the owner approves it in the PR that adds it); it is never added to make a red run green.

// exempt lists the relations without a workspace_id column, each with its reason.
var exempt = map[string]string{
	"public.outbox_relay_state":  "relay leader and lag state of the process, no tenant data (data-model 06)",
	"public.partition_registry":  "partition inventory of the platform job, no tenant data (U80)",
	"platform.schema_migrations": "migration bookkeeping, the app role has no grant",
	"platform.app_releases":      "release table, read-only for the app role",
}

// deferred lists tenant tables the suite cannot seed. It must stay empty: a deferred table gets no behavioural check, so any entry fails
// the run until the owner approves a time-bounded exception by changing this rule.
var deferred = map[string]string{}

// fkAllow lists foreign keys between tenant tables that are not workspace-scoped composite keys (schema.table.constraint).
var fkAllow = map[string]string{}

// definerAllow lists SECURITY DEFINER functions the app role may execute (regprocedure text).
var definerAllow = map[string]string{}

// viewAllow lists views without security_invoker, materialized and foreign tables the app role may read (schema.name).
var viewAllow = map[string]string{}

func reviewed(m map[string]string, key string) bool { return strings.TrimSpace(m[key]) != "" }

func listFailures() (f []string) {
	for name, m := range map[string]map[string]string{"exempt": exempt, "fkAllow": fkAllow, "definerAllow": definerAllow, "viewAllow": viewAllow} {
		for k, why := range m {
			if strings.TrimSpace(why) == "" {
				f = append(f, name+" entry "+k+" has no reason")
			}
		}
	}
	for k := range deferred {
		f = append(f, "deferred entry "+k+": deferred tenant tables are not allowed without owner approval")
	}
	return f
}
