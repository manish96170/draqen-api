-- expect: public-execute
-- the end state is judged: a later GRANT TO PUBLIC re-opens it
-- +module: platform
-- +phase: expand
-- +goose Up

CREATE FUNCTION ops.claim_consumer_inbox(p_consumer text, p_event uuid) RETURNS boolean
LANGUAGE plpgsql VOLATILE SECURITY DEFINER SET search_path = pg_catalog, pg_temp AS $f$ BEGIN RETURN NULL; END $f$;
REVOKE ALL ON FUNCTION ops.claim_consumer_inbox(text, uuid) FROM PUBLIC;
GRANT EXECUTE ON FUNCTION ops.claim_consumer_inbox(text, uuid) TO draqen_app;
ALTER FUNCTION ops.claim_consumer_inbox(text, uuid) OWNER TO draqen_definer;
GRANT EXECUTE ON FUNCTION ops.claim_consumer_inbox(text, uuid) TO PUBLIC;
