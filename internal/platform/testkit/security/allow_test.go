//go:build dbtest

package security

import (
	"context"
	"strings"
	"time"
)

// Every list below is fail closed: an entry needs a nonblank reason and an approval with all four fields (the reason, an owner, an
// expiry and a removal test), and anything not listed fails the run. A new entry is a security review decision (the owner approves it in
// the PR that adds it; CODEOWNERS guards this directory); it is never added to make a red run green.

// exempt lists the relations without a workspace_id column, each with its reason.
var exempt = map[string]string{
	"public.outbox_relay_state":  "relay leader, lag and per-scope position fence state (U107): a fence row is named by its workspace id and holds event ids and positions, never an envelope; system role only (data-model 06)",
	"public.partition_registry":  "partition inventory of the platform job, no tenant data (U80)",
	"public.partition_job_log":   "owner-only record of the partition drop job (F00-B97): no grant to any role, no tenant data",
	"public.partition_gate":      "write gate of the DEFAULT partitions, one row per PART table, no tenant data (U67)",
	"platform.schema_migrations": "migration bookkeeping, the app role has no grant",
	"platform.app_releases":      "release table, read-only for the app role",
	"public.feature_registry":    "global registry of flag keys, no tenant column, app SELECT only",
	"public.plans":               "global registry of plans, no tenant column, app SELECT only",
	"public.plan_entitlements":   "global registry of plan entitlements, no tenant column, app SELECT only",
	"public.job_kinds":           "global registry of job kinds, no tenant column, app SELECT only",
	"public.instance_config":     "instance configuration, no tenant column, no app privilege (the app reads instance_config_public)",
	"public.licenses":            "instance license record, no tenant column, no app privilege",
	"public.vouchers":            "instance voucher registry (data-model 06 13.11), no tenant column, no app privilege: tenants reach it only through definer functions of the billing unit",
	"public.retention_targets":   "instance registry of retainable classes (data-model 06 14.0), no tenant column, app and system SELECT only, seeded by migration (F00-U110)",
	"public.gate_types":          "instance registry of workflow gate types (data-model 06 3.11), no tenant column, app SELECT only, seeded by migration (F00-U108)",
	"public.rule_templates":      "instance registry of rule templates (data-model 06 3.10), no tenant column, app SELECT only, seeded by migration (F00-U108)",
	"public.setting_defs":        "instance registry mirror of the settings keys, no tenant column, app SELECT only (data-model 03 3.29)",
}

// tenantishCol lists the columns of an exempt relation whose name looks tenant-scoped but is not an isolation key (table|column).
var tenantishCol = map[string]string{
	"public.retention_targets|is_workspace_configurable": "the flag that says a class is configurable per workspace by an admin: a boolean, not a workspace key; the app role can only read the table",
	"public.licenses|customer":                           "the licensee name printed on the instance license: a label, not a workspace key; the app role has no privilege on the table",
}

// event is a named condition that ends an exemption before its date. landed is the machine check: true once the event has occurred.
type event struct {
	name   string
	landed func() bool
}

// deferred lists tenant tables the suite cannot seed. It must stay empty: a deferred table gets no behavioural check, so any entry fails
// the run until the owner approves a time-bounded exception by changing this rule.
var deferred = map[string]string{}

// fkAllow lists foreign keys between tenant tables that are not workspace-scoped composite keys (schema.table.constraint).
var fkAllow = map[string]string{}

// policyAllow lists policies applying to the app role whose expression is not the canonical tenant predicate (table|command letter).
var policyAllow = map[string]string{}

// approval is the sign-off an entry needs besides its reason: the owner, the hard expiry (a date YYYY-MM-DD, checked against the real
// clock: the run fails after it), and a removal test that returns an error as soon as the reason no longer holds (the table gained a
// tenant policy, the app role gained a write privilege, the function is gone). An entry that also names an event (see events) is
// checked by a machine-readable predicate as well. The run fails on an expired entry and on a failing removal test. cols is the
// exact reviewed column list (name:type) of an exempt relation, so a later change to the table fails the run until it is reviewed again.
type approval struct {
	owner, expires, cols string
	removal              func(context.Context, env, []table) error
}

func (a approval) live() bool {
	if strings.TrimSpace(a.owner) == "" || a.removal == nil {
		return false
	}
	exp, err := time.Parse("2006-01-02", a.expires)
	return err == nil && time.Now().Before(exp)
}

// reviewed: the entry has a reason and a live, complete approval. A reason alone is a free-text claim, not a review.
func reviewed(list, key, reason string) bool {
	a, ok := approvals[list+":"+key]
	return strings.TrimSpace(reason) != "" && ok && a.live()
}

func lists() map[string]map[string]string {
	return map[string]map[string]string{"exempt": exempt, "fkAllow": fkAllow, "definerAllow": definerAllow, "viewAllow": viewAllow,
		"policyAllow": policyAllow, "seedPlan": seedReasons(), "inertPolicy": inertPolicy, "tenantishCol": tenantishCol}
}

func listFailures(ctx context.Context, e env, tabs []table) (f []string) {
	all := lists()
	for name, m := range all {
		for k, why := range m {
			if strings.TrimSpace(why) == "" {
				f = append(f, name+" entry "+k+" has no reason")
			} else if !reviewed(name, k, why) {
				f = append(f, name+" entry "+k+" needs a live approval with owner, a future expiry date and a removal test")
			}
		}
	}
	for k, a := range approvals {
		if l, key, _ := strings.Cut(k, ":"); all[l] == nil || all[l][key] == "" {
			f = append(f, "approval "+k+" has no matching entry")
		} else if a.removal != nil {
			if err := a.removal(ctx, e, tabs); err != nil {
				f = append(f, "removal test of "+k+" fails, the reason no longer holds: "+err.Error())
			}
		}
	}
	for k, ev := range events {
		switch {
		case ev.name == "" || ev.landed == nil:
			f = append(f, "event of "+k+" has no name or no landed predicate: an event needs a machine-checkable condition")
		case approvals[k].owner == "":
			f = append(f, "event of "+k+" has no approval")
		case ev.landed():
			f = append(f, "approval "+k+": event \""+ev.name+"\" occurred: remove the exemption")
		}
	}
	for k := range deferred {
		f = append(f, "deferred entry "+k+": deferred tenant tables are not allowed without owner approval")
	}
	return f
}
