-- +module: collab
-- +phase: expand
-- Owner: F12 module (collab), unit F12-U01 follow-up (B61-COLLAB1, B61-COLLAB2, data-model 04 section 13.10). collab_tickets_used gets a COLUMN grant for draqen_app, SELECT and INSERT on
-- (jti, expires_at) and nothing at table level: the single-use claim is INSERT ... ON CONFLICT DO NOTHING RETURNING, which needs both. No runtime role gets DELETE. Expired rows are purged by
-- doc.purge_expired_collab_tickets() (bigint: the number of rows deleted): SECURITY DEFINER, owner draqen_definer, search_path pinned, EXECUTE for draqen_system only (the doc.sweep_rooms minute
-- job calls it). draqen_definer gets SELECT (expires_at) and DELETE on the table for it; it is the function owner, not a runtime role. The function is created by the migration role and handed
-- over with ALTER FUNCTION ... OWNER inside a lent CREATE on schema doc, as in 20261210120100_claim_functions.sql, so no SET LOCAL ROLE window is needed.
-- USAGE on schema doc is lent to draqen_app like on schema sla (the schema holds no object it may execute).
-- +goose Up
CREATE SCHEMA IF NOT EXISTS doc;
REVOKE ALL ON SCHEMA doc FROM PUBLIC;
GRANT USAGE ON SCHEMA doc TO draqen_app, draqen_system, draqen_definer;
GRANT SELECT (jti, expires_at), INSERT (jti, expires_at) ON collab_tickets_used TO draqen_app;
GRANT SELECT (expires_at), DELETE ON collab_tickets_used TO draqen_definer;
CREATE FUNCTION doc.purge_expired_collab_tickets() RETURNS bigint
LANGUAGE plpgsql VOLATILE SECURITY DEFINER SET search_path = pg_catalog, pg_temp AS $f$
DECLARE
  n bigint;
BEGIN
  DELETE FROM public.collab_tickets_used WHERE expires_at < now();
  GET DIAGNOSTICS n = ROW_COUNT;
  RETURN n;
END
$f$;
REVOKE ALL ON FUNCTION doc.purge_expired_collab_tickets() FROM PUBLIC;
GRANT EXECUTE ON FUNCTION doc.purge_expired_collab_tickets() TO draqen_system;
GRANT CREATE ON SCHEMA doc TO draqen_definer;
ALTER FUNCTION doc.purge_expired_collab_tickets() OWNER TO draqen_definer;
REVOKE CREATE ON SCHEMA doc FROM draqen_definer;
