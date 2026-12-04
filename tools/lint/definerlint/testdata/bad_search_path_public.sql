-- expect: search-path
-- public in the search_path
-- +module: platform
-- +phase: expand
-- +goose Up

CREATE FUNCTION ops.claim_consumer_inbox(p_consumer text, p_event uuid) RETURNS boolean
LANGUAGE plpgsql VOLATILE SECURITY DEFINER SET search_path = pg_catalog, public AS $f$ BEGIN RETURN NULL; END $f$;
REVOKE ALL ON FUNCTION ops.claim_consumer_inbox(text, uuid) FROM PUBLIC;
GRANT EXECUTE ON FUNCTION ops.claim_consumer_inbox(text, uuid) TO draqen_app;
ALTER FUNCTION ops.claim_consumer_inbox(text, uuid) OWNER TO draqen_definer;
