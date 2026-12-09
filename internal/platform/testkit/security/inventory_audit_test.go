//go:build dbtest

package security

// SECURITY DEFINER functions of the audit schema: the reason of the pinned inventory (definerAllow) and the pinned
// owner|EXECUTE|search_path (definerPins). One file per module, so lanes do not edit the same lines.
var _ = addDefiner(map[string]string{
	"audit.write(text,text,text,text,uuid,jsonb)":                                      "app write path of the audit log (context workspace)",
	"audit.write(text,text,text,text,uuid,jsonb,uuid,text,text,inet,text,jsonb,jsonb)": "app write path of the audit log with the personal payload (context workspace, U69)",
}, map[string]string{
	"audit.write(text,text,text,text,uuid,jsonb)":                                      "draqen_definer|draqen_app,draqen_definer|search_path=pg_catalog, audit",
	"audit.write(text,text,text,text,uuid,jsonb,uuid,text,text,inet,text,jsonb,jsonb)": "draqen_definer|draqen_app,draqen_definer|search_path=pg_catalog, audit",
})
