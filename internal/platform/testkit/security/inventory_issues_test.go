//go:build dbtest

package security

// SECURITY DEFINER functions of the issues schema: the reason of the pinned inventory (definerAllow) and the pinned
// owner|EXECUTE|search_path (definerPins). One file per module, so lanes do not edit the same lines.
var _ = addDefiner(map[string]string{
	"issues.reassign_user(uuid,uuid,uuid,integer)": "rewrites the user references of domain 02 for the placeholder merge, context workspace only, column grants of the definer",
}, map[string]string{
	"issues.reassign_user(uuid,uuid,uuid,integer)": "draqen_definer|draqen_app,draqen_definer|search_path=pg_catalog, pg_temp",
})
