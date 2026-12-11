-- +module: email
-- +phase: expand
-- Owner: F16 module (email), written by F14 (follow-up of F14-44, data-model 05 section 7.6)
-- email.resolve_email_provider_message(text, text) becomes deterministic: it returns its row only when exactly one message matches (provider, id). Ids are unique per workspace (20261210131000) but not
-- across workspaces (imap ids are per mailbox), so an id held by several workspaces is ambiguous and returns no row (fail closed; the webhook is acknowledged and ignored per RULE-57), never an arbitrary tenant.
-- Same signature, owner and grants (EXECUTE for draqen_system only). The function is owned by draqen_definer, so it is replaced inside the SET LOCAL ROLE window of 20260101000650 (CREATE on schema email
-- lent and taken back; the window is listed in tools/lint/migrationlint/roleswitch.go) and the grant block is repeated.
-- +goose Up
GRANT CREATE ON SCHEMA email TO draqen_definer;
SET LOCAL ROLE draqen_definer;
CREATE OR REPLACE FUNCTION email.resolve_email_provider_message(p_provider text, p_message_id text) RETURNS TABLE (r_workspace uuid, r_message uuid)
LANGUAGE plpgsql STABLE SECURITY DEFINER SET search_path = pg_catalog, pg_temp AS $f$
BEGIN
  RETURN QUERY
    WITH hits AS (SELECT m.workspace_id AS w, m.id AS i FROM public.email_messages m WHERE m.provider = p_provider AND m.provider_message_id = p_message_id LIMIT 2)
    SELECT h.w, h.i FROM hits h WHERE (SELECT count(*) FROM hits) = 1;
END
$f$;
REVOKE ALL ON FUNCTION email.resolve_email_provider_message(text, text) FROM PUBLIC;
GRANT EXECUTE ON FUNCTION email.resolve_email_provider_message(text, text) TO draqen_system;
RESET ROLE;
REVOKE CREATE ON SCHEMA email FROM draqen_definer;

SELECT ops.check_roles(true);
