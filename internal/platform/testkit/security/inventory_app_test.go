//go:build dbtest

package security

// SECURITY DEFINER functions of the app schema: the reason of the pinned inventory (definerAllow) and the pinned
// owner|EXECUTE|search_path (definerPins). One file per module, so lanes do not edit the same lines.
var _ = addDefiner(map[string]string{
	"app.set_context(uuid,uuid,text,text,uuid,boolean)": "sets the context GUCs for the caller's workspace",
}, map[string]string{
	"app.set_context(uuid,uuid,text,text,uuid,boolean)": "draqen_definer|draqen_app,draqen_definer,draqen_worker|search_path=pg_catalog",
})
