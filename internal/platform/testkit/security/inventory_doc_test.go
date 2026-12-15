//go:build dbtest

package security

// SECURITY DEFINER functions of the doc schema (F12-U01, B61-COLLAB2): the reason of the pinned inventory (definerAllow) and the pinned
// owner|EXECUTE|search_path (definerPins). One file per module, so lanes do not edit the same lines.
var _ = addDefiner(map[string]string{
	"doc.purge_expired_collab_tickets()": "deletes the expired rows of collab_tickets_used (no tenant data, no argument), returns the count, draqen_system",
}, map[string]string{
	"doc.purge_expired_collab_tickets()": "draqen_definer|draqen_definer,draqen_system|search_path=pg_catalog, pg_temp",
})
