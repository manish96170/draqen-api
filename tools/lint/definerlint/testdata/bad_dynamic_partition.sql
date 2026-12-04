-- expect: dynamic-ddl
-- partition DDL inside a function body
-- +module: platform
-- +phase: expand
-- +goose Up

CREATE FUNCTION ops.make_part(d date) RETURNS void LANGUAGE plpgsql VOLATILE SET search_path = pg_catalog AS $f$ BEGIN EXECUTE 'CREATE TABLE ops.x PARTITION OF ops.p DEFAULT'; END $f$;
REVOKE ALL ON FUNCTION ops.make_part(date) FROM PUBLIC;
