-- expect: workspace-arg
-- an unnamed uuid argument could be the workspace
-- +module: platform
-- +phase: expand
-- +goose Up

CREATE FUNCTION ops.read_outbox_envelope(uuid, timestamptz) RETURNS jsonb
LANGUAGE plpgsql STABLE SECURITY DEFINER SET search_path = pg_catalog, pg_temp AS $f$ BEGIN RETURN NULL; END $f$;
REVOKE ALL ON FUNCTION ops.read_outbox_envelope(uuid, timestamptz) FROM PUBLIC;
GRANT EXECUTE ON FUNCTION ops.read_outbox_envelope(uuid, timestamptz) TO draqen_app;
ALTER FUNCTION ops.read_outbox_envelope(uuid, timestamptz) OWNER TO draqen_definer;
