//go:build dbtest

package security

// SECURITY DEFINER functions of the email schema (F14-44): the reason of the pinned inventory (definerAllow) and the pinned
// owner|EXECUTE|search_path (definerPins). One file per module, so lanes do not edit the same lines.
var _ = addDefiner(map[string]string{
	"email.resolve_inbound_address(text)":             "pre-tenant resolution of an inbound mail address: (workspace_id, email_address_id, intake_source_id) of an enabled address only, draqen_system",
	"email.resolve_email_provider_message(text,text)": "pre-tenant resolution of a provider message id for bounce and complaint webhooks: (workspace_id, email_message_id) only, draqen_system",
}, map[string]string{
	"email.resolve_inbound_address(text)":             "draqen_definer|draqen_definer,draqen_system|search_path=pg_catalog, pg_temp",
	"email.resolve_email_provider_message(text,text)": "draqen_definer|draqen_definer,draqen_system|search_path=pg_catalog, pg_temp",
})

func init() {
	rolePins["public.email_addresses|definer_resolve_read"] = pin{"r", def, "true", "", true}
	rolePins["public.email_messages|definer_resolve_read"] = pin{"r", def, "true", "", true}
}
