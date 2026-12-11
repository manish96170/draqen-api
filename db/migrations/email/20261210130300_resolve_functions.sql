-- +module: email
-- +phase: expand
-- Owner: F16 module (email), written by F14 (F14-44, data-model 05 section 13 step 11 and 7.6)
-- email.resolve_inbound_address(p_address text) and email.resolve_email_provider_message(p_provider text, p_message_id text): the pre-tenant resolvers of the inbound mail pipeline and the
-- bounce and complaint webhooks. SECURITY DEFINER, owner draqen_definer, EXECUTE for draqen_system only. They return ids and nothing else: (workspace_id, email_address_id, intake_source_id) of an enabled
-- address, and (workspace_id, email_message_id) of a message. The address argument is text (lower-cased inside, so the pinned signature stays); the comparison is the citext equality operator written schema-qualified (the search path is pg_catalog), the
-- form that can use the unique index ux_email_addresses_address. draqen_definer gets column grants and one SELECT policy per table, no write. No dynamic SQL. CREATE on schema email is lent to draqen_definer for the ownership change only.
-- Grants: EXECUTE for draqen_system.
-- +goose Up
CREATE SCHEMA IF NOT EXISTS email;
REVOKE ALL ON SCHEMA email FROM PUBLIC;
GRANT USAGE ON SCHEMA email TO draqen_app, draqen_system, draqen_definer;
CREATE POLICY definer_resolve_read ON email_addresses FOR SELECT TO draqen_definer USING (true);
CREATE POLICY definer_resolve_read ON email_messages FOR SELECT TO draqen_definer USING (true);
GRANT SELECT (id, workspace_id, intake_source_id, address, is_enabled) ON email_addresses TO draqen_definer;
GRANT SELECT (id, workspace_id, provider, provider_message_id) ON email_messages TO draqen_definer;
CREATE FUNCTION email.resolve_inbound_address(p_address text) RETURNS TABLE (r_workspace uuid, r_address uuid, r_source uuid)
LANGUAGE plpgsql STABLE SECURITY DEFINER SET search_path = pg_catalog, pg_temp AS $f$
BEGIN
  RETURN QUERY SELECT a.workspace_id, a.id, a.intake_source_id FROM public.email_addresses a WHERE a.address OPERATOR(public.=) lower(p_address)::public.citext AND a.is_enabled LIMIT 1;
END
$f$;
CREATE FUNCTION email.resolve_email_provider_message(p_provider text, p_message_id text) RETURNS TABLE (r_workspace uuid, r_message uuid)
LANGUAGE plpgsql STABLE SECURITY DEFINER SET search_path = pg_catalog, pg_temp AS $f$
BEGIN
  RETURN QUERY SELECT m.workspace_id, m.id FROM public.email_messages m WHERE m.provider = p_provider AND m.provider_message_id = p_message_id ORDER BY m.id LIMIT 1;
END
$f$;
REVOKE ALL ON FUNCTION email.resolve_inbound_address(text) FROM PUBLIC;
REVOKE ALL ON FUNCTION email.resolve_email_provider_message(text, text) FROM PUBLIC;
GRANT EXECUTE ON FUNCTION email.resolve_inbound_address(text) TO draqen_system;
GRANT EXECUTE ON FUNCTION email.resolve_email_provider_message(text, text) TO draqen_system;
GRANT CREATE ON SCHEMA email TO draqen_definer;
ALTER FUNCTION email.resolve_inbound_address(text) OWNER TO draqen_definer;
ALTER FUNCTION email.resolve_email_provider_message(text, text) OWNER TO draqen_definer;
REVOKE CREATE ON SCHEMA email FROM draqen_definer;
