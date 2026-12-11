//go:build dbtest

package security

// SECURITY DEFINER functions of the sla schema (F14-44): the reason of the pinned inventory (definerAllow) and the pinned
// owner|EXECUTE|search_path (definerPins). One file per module, so lanes do not edit the same lines.
var _ = addDefiner(map[string]string{
	"sla.claim_due_sla(integer)": "cross-tenant claim of running SLA timers that are due: (workspace_id, id) only, lease on next_check_at, draqen_system",
}, map[string]string{
	"sla.claim_due_sla(integer)": "draqen_definer|draqen_definer,draqen_system|search_path=pg_catalog, pg_temp",
})

func init() {
	rolePins["public.issue_sla|definer_claim_read"] = pin{"r", def, "true", "", true}
	rolePins["public.issue_sla|definer_claim_lease"] = pin{"w", def, "true", "true", true}
}
