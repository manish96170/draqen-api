//go:build dbtest

package security

import (
	"strings"
	"time"
)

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

// policyAllow lists policies whose expression is not the canonical tenant predicate (table|command letter), e.g. a narrowing extra condition.
var policyAllow = map[string]string{}

// viewAllow lists views without security_invoker, materialized and foreign tables the app role may read (schema.name).
var viewAllow = map[string]string{}

// approval is the sign-off an entry needs besides its reason: who approved it, when it lapses, and for an exempt relation the exact
// reviewed column list (name:type), so a later change to the table fails the run until it is reviewed again. The approver is a
// security reviewer (CODEOWNERS guards this file); the date is YYYY-MM-DD.
type approval struct{ owner, expires, cols string }

var approvals = map[string]approval{
	"exempt:public.outbox_relay_state": {"security-reviewers", "2027-06-30", "lag_seconds:int4,last_relayed_at:timestamptz,last_relayed_ref:jsonb,leader_id:text,lease_until:timestamptz,paused:bool,relay_name:text,topics:_text"},
	"exempt:public.partition_registry": {"security-reviewers", "2027-06-30", "archive_s3_key:text,class:text,created_at:timestamptz,detached_at:timestamptz,dropped_at:timestamptz,held_rows:int8,parent_table:text,partition_name:text,range_from:timestamptz,range_to:timestamptz,row_estimate:int8,size_bytes:int8,state:text"},
	"exempt:platform.schema_migrations": {"security-reviewers", "2027-06-30",
		"applied_at:timestamptz,checksum:text,dirty:bool,duration_ms:int4,module:text,name:text,phase:text,release:text,version:int8"},
	"exempt:platform.app_releases": {"security-reviewers", "2027-06-30", "deployed_at:timestamptz,git_sha:text,min_compatible_release:text,release:text"},
}

// reviewed: the entry has a reason and a live approval. A reason alone is a free-text claim, not a review.
func reviewed(list string, m map[string]string, key string) bool {
	a, ok := approvals[list+":"+key]
	exp, err := time.Parse("2006-01-02", a.expires)
	return strings.TrimSpace(m[key]) != "" && ok && strings.TrimSpace(a.owner) != "" && err == nil && time.Now().Before(exp)
}

func listFailures() (f []string) {
	lists := map[string]map[string]string{"exempt": exempt, "fkAllow": fkAllow, "definerAllow": definerAllow, "viewAllow": viewAllow, "policyAllow": policyAllow}
	for name, m := range lists {
		for k, why := range m {
			if strings.TrimSpace(why) == "" {
				f = append(f, name+" entry "+k+" has no reason")
			} else if !reviewed(name, m, k) {
				f = append(f, name+" entry "+k+" has no live approval (owner and a future expiry) in approvals")
			}
		}
	}
	for k := range approvals {
		if l, key, _ := strings.Cut(k, ":"); lists[l] == nil || lists[l][key] == "" {
			f = append(f, "approval "+k+" has no matching entry")
		}
	}
	for k := range deferred {
		f = append(f, "deferred entry "+k+": deferred tenant tables are not allowed without owner approval")
	}
	return f
}
