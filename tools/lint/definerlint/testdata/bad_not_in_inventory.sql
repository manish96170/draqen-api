-- expect: inventory
-- a definer function that is not a row of 3.0.3
-- +module: platform
-- +phase: expand
-- +goose Up

CREATE FUNCTION ops.sneaky_read(p_id uuid) RETURNS boolean
LANGUAGE plpgsql VOLATILE SECURITY DEFINER SET search_path = pg_catalog, pg_temp AS $f$ BEGIN RETURN NULL; END $f$;
REVOKE ALL ON FUNCTION ops.sneaky_read(uuid) FROM PUBLIC;
GRANT EXECUTE ON FUNCTION ops.sneaky_read(uuid) TO draqen_app;
ALTER FUNCTION ops.sneaky_read(uuid) OWNER TO draqen_definer;
