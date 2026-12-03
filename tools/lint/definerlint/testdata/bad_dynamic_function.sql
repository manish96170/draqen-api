-- expect: dynamic-ddl
-- function DDL through EXECUTE inside a function body
-- +module: platform
-- +phase: expand
-- +goose Up

CREATE FUNCTION ops.dyn() RETURNS void LANGUAGE plpgsql VOLATILE SET search_path = pg_catalog AS $d$ BEGIN EXECUTE 'CREATE FUNCTION ops.dyn2() RETURNS int LANGUAGE sql SECURITY DEFINER AS $$ SELECT 1 $$'; END $d$;
