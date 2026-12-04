-- expect: none
-- a PRE function may take the workspace as an argument
-- +module: platform
-- +phase: expand
-- +goose Up

CREATE FUNCTION auth.resolve_realm(iss text, aud text, hint_workspace uuid) RETURNS jsonb
LANGUAGE plpgsql STABLE SECURITY DEFINER SET search_path = pg_catalog, auth AS $f$ BEGIN RETURN NULL; END $f$;
REVOKE ALL ON FUNCTION auth.resolve_realm(text, text, uuid) FROM PUBLIC;
GRANT EXECUTE ON FUNCTION auth.resolve_realm(text, text, uuid) TO draqen_authn;
ALTER FUNCTION auth.resolve_realm(text, text, uuid) OWNER TO draqen_definer;
