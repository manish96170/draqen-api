-- expect: inventory
-- a shipped function with another argument list is a different, uninventoried function
-- +module: platform
-- +phase: expand
-- +goose Up

CREATE FUNCTION ops.claim_consumer_inbox(p_consumer text, p_event uuid, p_extra int) RETURNS boolean
LANGUAGE plpgsql VOLATILE SECURITY DEFINER SET search_path = pg_catalog, pg_temp AS $f$ BEGIN RETURN NULL; END $f$;
REVOKE ALL ON FUNCTION ops.claim_consumer_inbox(text, uuid, integer) FROM PUBLIC;
GRANT EXECUTE ON FUNCTION ops.claim_consumer_inbox(text, uuid, integer) TO draqen_app;
ALTER FUNCTION ops.claim_consumer_inbox(text, uuid, integer) OWNER TO draqen_definer;
