-- expect: inventory
-- ALTER FUNCTION ... SECURITY DEFINER turns an invoker function into a definer
-- +module: platform
-- +phase: expand
-- +goose Up

CREATE FUNCTION ops.quiet(p_id uuid) RETURNS int LANGUAGE sql STABLE SET search_path = pg_catalog AS $f$ SELECT 1 $f$;
REVOKE ALL ON FUNCTION ops.quiet(uuid) FROM PUBLIC;
GRANT EXECUTE ON FUNCTION ops.quiet(uuid) TO draqen_app;
ALTER FUNCTION ops.quiet(uuid) OWNER TO draqen_definer;
ALTER FUNCTION ops.quiet(uuid) SECURITY DEFINER;
