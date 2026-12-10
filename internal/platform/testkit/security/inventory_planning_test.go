//go:build dbtest

package security

// SECURITY DEFINER functions of the planning schema (F10-92): the reason of the pinned inventory (definerAllow) and the pinned
// owner|EXECUTE|search_path (definerPins). One file per module, so lanes do not edit the same lines.
var _ = addDefiner(map[string]string{
	"planning.claim_due_view_subscriptions(integer)":  "cross-tenant claim of due view subscriptions: (workspace_id, id) only, lease on next_check_at, draqen_system",
	"planning.claim_due_schedules(integer)":           "cross-tenant claim of due dashboard report schedules: (workspace_id, id) only, lease on next_run_at, draqen_system",
	"planning.claim_idle_rooms(integer,integer,text)": "cross-tenant claim of idle document rooms for the compactor: (workspace_id, document_id) only, lease columns, draqen_system",
	"planning.claim_due_kb_publications(integer)":     "cross-tenant scan of KB articles whose scheduled publication is due: (workspace_id, id) only, read only, draqen_system",
}, map[string]string{
	"planning.claim_due_view_subscriptions(integer)":  "draqen_definer|draqen_definer,draqen_system|search_path=pg_catalog, pg_temp",
	"planning.claim_due_schedules(integer)":           "draqen_definer|draqen_definer,draqen_system|search_path=pg_catalog, pg_temp",
	"planning.claim_idle_rooms(integer,integer,text)": "draqen_definer|draqen_definer,draqen_system|search_path=pg_catalog, pg_temp",
	"planning.claim_due_kb_publications(integer)":     "draqen_definer|draqen_definer,draqen_system|search_path=pg_catalog, pg_temp",
})

func init() {
	const pub = "draqen_public"
	pubWS := `(workspace_id = (NULLIF(current_setting('app.workspace_id'::text, true), ''::text))::uuid)`
	for _, t := range []string{"saved_view_subscriptions", "dashboard_schedules", "doc_rooms"} {
		rolePins["public."+t+"|definer_claim_read"] = pin{"r", def, "true", "", true}
		rolePins["public."+t+"|definer_claim_lease"] = pin{"w", def, "true", "true", true}
	}
	rolePins["public.kb_articles|definer_claim_read"] = pin{"r", def, "true", "", true}
	rolePins["public.kb_articles|public_read"] = pin{"r", pub, `(` + pubWS + ` AND (audience = 'public'::text) AND (status = 'published'::text) AND (deleted_at IS NULL))`, "", true}
	rolePins["public.kb_categories|public_read"] = pin{"r", pub, `(` + pubWS + ` AND (audience = 'public'::text) AND (deleted_at IS NULL) AND (archived_at IS NULL))`, "", true}
}
