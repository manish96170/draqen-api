-- expect: public-execute
-- REVOKE GRANT OPTION FOR does not take EXECUTE away from PUBLIC
-- +module: platform
-- +phase: expand
-- +goose Up

CREATE FUNCTION ops.claim_consumer_inbox(p_consumer text, p_event uuid) RETURNS boolean
LANGUAGE plpgsql VOLATILE SECURITY DEFINER SET search_path = pg_catalog, pg_temp AS $f$ BEGIN RETURN NULL; END $f$;
REVOKE GRANT OPTION FOR EXECUTE ON FUNCTION ops.claim_consumer_inbox(text, uuid) FROM PUBLIC;
GRANT EXECUTE ON FUNCTION ops.claim_consumer_inbox(text, uuid) TO draqen_app;
ALTER FUNCTION ops.claim_consumer_inbox(text, uuid) OWNER TO draqen_definer;
