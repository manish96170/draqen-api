-- expect: none
-- a SECURITY INVOKER function is not inventoried
-- +module: platform
-- +phase: expand
-- +goose Up

CREATE FUNCTION ops.helper(p_ws uuid) RETURNS int LANGUAGE sql IMMUTABLE SET search_path = pg_catalog AS $f$ SELECT 1 $f$;
