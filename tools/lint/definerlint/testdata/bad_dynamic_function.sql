-- expect: dynamic-ddl
-- function DDL inside a DO block
-- +module: platform
-- +phase: expand
-- +goose Up

DO $d$ BEGIN EXECUTE 'CREATE FUNCTION ops.dyn() RETURNS int LANGUAGE sql SECURITY DEFINER AS $$ SELECT 1 $$'; END $d$;
