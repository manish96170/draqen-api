//go:build dbtest

package security

// SECURITY DEFINER functions of the config schema: the reason of the pinned inventory (definerAllow) and the pinned
// owner|EXECUTE|search_path (definerPins). One file per module, so lanes do not edit the same lines.
var _ = addDefiner(map[string]string{
	"config.resolve_custom_domain(text)": "workspace and purpose of the ACTIVE custom domain of a host (edge routing before the tenant is known), four columns of active rows only",
}, map[string]string{
	"config.resolve_custom_domain(text)": "draqen_definer|draqen_app,draqen_definer|search_path=pg_catalog, pg_temp",
})
