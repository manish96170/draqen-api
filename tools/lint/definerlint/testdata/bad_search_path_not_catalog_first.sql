-- expect: search-path
-- pg_catalog must come first
-- +module: platform
-- +phase: expand
-- +goose Up

CREATE FUNCTION ops.claim_consumer_inbox(p_consumer text, p_event uuid) RETURNS boolean
LANGUAGE plpgsql VOLATILE SECURITY DEFINER SET search_path = ops, pg_catalog AS $f$ BEGIN RETURN NULL; END $f$;
REVOKE ALL ON FUNCTION ops.claim_consumer_inbox(text, uuid) FROM PUBLIC;
GRANT EXECUTE ON FUNCTION ops.claim_consumer_inbox(text, uuid) TO draqen_app;
ALTER FUNCTION ops.claim_consumer_inbox(text, uuid) OWNER TO draqen_definer;
