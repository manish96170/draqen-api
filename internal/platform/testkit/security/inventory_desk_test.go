//go:build dbtest

package security

// SECURITY DEFINER functions of the desk schema (F14-44): the reason of the pinned inventory (definerAllow) and the pinned
// owner|EXECUTE|search_path (definerPins). One file per module, so lanes do not edit the same lines.
var _ = addDefiner(map[string]string{
	"desk.claim_due_csat(integer)":   "cross-tenant claim of CSAT surveys that are due: (workspace_id, id) only, lease on lease_until, draqen_system",
	"desk.resolve_csat_token(bytea)": "pre-tenant resolution of a survey link by the hash of its token: (workspace_id, survey_id) only, draqen_system",
}, map[string]string{
	"desk.claim_due_csat(integer)":   "draqen_definer|draqen_definer,draqen_system|search_path=pg_catalog, pg_temp",
	"desk.resolve_csat_token(bytea)": "draqen_definer|draqen_definer,draqen_system|search_path=pg_catalog, pg_temp",
})

func init() {
	rolePins["public.csat_surveys|definer_claim_read"] = pin{"r", def, "true", "", true}
	rolePins["public.csat_surveys|definer_claim_lease"] = pin{"w", def, "true", "true", true}
}
