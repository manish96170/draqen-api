//go:build dbtest

package security

import "fmt"

// Only a policy that applies to the app role (PUBLIC or the role itself) must test app.workspace_id with the one reviewed predicate. A
// policy TO another role (draqen_system, draqen_definer) is reviewed here, one pin each, by role, command, kind and exact expressions as
// PostgreSQL prints them; the restrictive ones included (they narrow the PUBLIC policy for that role). A new, changed or vanished policy
// of that kind fails the run until its pin is reviewed again. The roles and policies are those of migrations 500 and 520.
type pin struct {
	cmd, roles, qual, check string
	permissive              bool
}

const (
	nilWS  = `(workspace_id = '00000000-0000-0000-0000-000000000000'::uuid)`
	isNull = `(workspace_id IS NULL)`
	alert  = `((workspace_id IS NULL) AND (type = 'system.outbox_lag_alert'::text))`
	sys    = "draqen_system"
	def    = "draqen_definer"
)

var rolePins = map[string]pin{
	"public.feature_flags|instance_defaults":    {"r", def, isNull, "", true},
	"public.jobs|definer_system_payload":        {"r", def, isNull, "", true},
	"public.jobs|system_claim_read":             {"r", sys, "true", "", true},
	"public.jobs|system_claim_write":            {"w", sys, "true", "true", true},
	"public.jobs|system_claim_insert":           {"a", sys, "", isNull, true},
	"public.jobs|system_insert_nil_only":        {"a", sys, "", isNull, false},
	"public.outbox|definer_instance_envelope":   {"r", def, isNull, "", true},
	"public.outbox|definer_tenant_envelope":     {"r", def, canonPredicate, "", true},
	"public.outbox|system_relay_read":           {"r", sys, "true", "", true},
	"public.outbox|system_relay_write":          {"w", sys, "true", "true", true},
	"public.outbox|system_alert_insert":         {"a", sys, "", alert, true},
	"public.outbox|system_insert_nil_only":      {"a", sys, "", alert, false},
	"public.consumer_inbox|system_inbox_read":   {"r", sys, isNull, "", true},
	"public.consumer_inbox|system_inbox_insert": {"a", sys, "", isNull, true},
	"public.consumer_inbox|system_nil_only":     {"*", sys, isNull, isNull, false},
	"public.audit_log|system_seal_read":         {"r", sys, "true", "", true},
	"public.audit_log|system_seal_write":        {"w", sys, "true", "true", true},
	"public.daily_job_runs|system_runs":         {"*", sys, nilWS, nilWS, true},
	"public.daily_job_runs|system_nil_only":     {"*", sys, nilWS, nilWS, false},
	"public.rate_limit_buckets|limiter_definer": {"*", def, "true", "true", true},
	"public.rate_limit_buckets|system_buckets":  {"*", sys, "true", "true", true},
}

// phasedPins are pinned policies a contract migration drops. Before that migration is recorded in platform.schema_migrations the policy must match
// its pin exactly (and its absence fails); once it is recorded the policy must not exist (a resurrected one fails, whatever its text). The value is
// the contract version. system_buckets: dropped by 20260101000640 once U97 landed; draqen_system has no privilege on the table either way.
var phasedPins = map[string]int64{"public.rate_limit_buckets|system_buckets": contractVersion}

const contractVersion = 20260101000640

// contractRecorded reports whether the runner recorded the platform contract file of that version. The suite's pool is the app role, which cannot
// read the migration table, so the declared owner step probes it (the statement fails when the row exists).
func contractRecorded(e env, version int64) bool {
	if e.owner == nil { // a run without the owner step (the privileged-role checks) cannot see the phase: the strict pin applies
		return false
	}
	return e.owner(fmt.Sprintf(`DO $$ BEGIN IF EXISTS (SELECT 1 FROM platform.schema_migrations WHERE module = 'platform' AND version = %d AND phase = 'contract' AND NOT dirty)
 THEN RAISE EXCEPTION 'contract recorded'; END IF; END $$`, version)) != nil
}

// inertPolicy lists the pinned policies that are only harmless because of a state of the grants (see approvals). Empty since U97.
var inertPolicy = map[string]string{}

// rolePolicyFailures checks every policy that does not apply to the app role against its pin, and every pin against the catalogue.
func rolePolicyFailures(tabs []table) (f []string) {
	seen := map[string]bool{}
	for _, t := range tabs {
		for _, p := range t.Policies {
			if p.app {
				continue
			}
			key := t.full() + "|" + p.name
			seen[key] = true
			want, ok := rolePins[key]
			if v, phased := phasedPins[key]; phased && t.Contracted && v != 0 {
				f = append(f, key+": policy returned after the contract migration recorded in schema_migrations dropped it")
				continue
			}
			got := pin{p.cmd, p.roles, p.qual, p.check, p.permissive}
			switch {
			case !ok:
				f = append(f, fmt.Sprintf("%s: policy TO %s is not pinned in rolePins (cmd %s, using %q, check %q)", key, p.roles, p.cmd, p.qual, p.check))
			case got != want:
				f = append(f, fmt.Sprintf("%s: policy differs from its pin: have %+v, reviewed %+v", key, got, want))
			}
		}
	}
	for key := range rolePins {
		if !seen[key] && !contractedPin(tabs, key) {
			f = append(f, key+": pinned policy is gone, renamed or now applies to the app role: review and update rolePins")
		}
	}
	return f
}

func contractedPin(tabs []table, key string) bool {
	_, phased := phasedPins[key]
	return phased && len(tabs) > 0 && tabs[0].Contracted
}
