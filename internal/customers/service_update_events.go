package customers

import (
	"slices"
	"strings"
)

// updateEvents are the events of one patch: the rollup customer.updated (names of the changed fields, one per transaction), plus the specific
// ones: tier, owner, SLA pins and contract (no values, F14 5.1).
func updateEvents(old, c Customer, changed []string) []pending {
	evs := []pending{{typ: evUpdated, c: c, body: map[string]any{"customer": snap(c), "changed": changed}, from: map[string]any{"changed": changed}, act: "update"}}
	if slices.Contains(changed, "tier_id") {
		evs = append(evs, pending{typ: evTierChanged, c: c, body: map[string]any{"from_tier_id": old.TierID, "to_tier_id": c.TierID}, act: "update"})
	}
	if slices.Contains(changed, "owner_id") {
		evs = append(evs, pending{typ: evOwnerChanged, c: c, body: map[string]any{"from_user_id": old.OwnerID, "to_user_id": c.OwnerID}, act: "update"})
	}
	if slices.Contains(changed, "sla_policy_id") || slices.Contains(changed, "sla_calendar_id") {
		evs = append(evs, pending{typ: evSLAChanged, c: c, body: map[string]any{"sla_policy_id": c.SLAPolicyID, "calendar_id": c.SLACalendarID,
			"previous": map[string]any{"sla_policy_id": old.SLAPolicyID, "calendar_id": old.SLACalendarID}}, act: "update"})
	}
	for _, n := range changed {
		if slices.Contains([]string{"contract_plan", "contract_start", "contract_end", "arr_cents", "currency"}, n) {
			evs = append(evs, pending{typ: evContractUpdated, c: c, body: map[string]any{"contract_changed": true, "audit_reason": strings.Join(contractNames(changed), ":")}, act: "update"})
			break
		}
	}
	return evs
}

func contractNames(changed []string) (out []string) {
	for _, n := range changed {
		if slices.Contains([]string{"contract_plan", "contract_start", "contract_end", "arr_cents", "currency"}, n) {
			out = append(out, n)
		}
	}
	return out
}
