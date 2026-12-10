-- +module: platform
-- +phase: expand
-- Owner: F00 (lane A, follow-up of F03-37 open item 2). Instance rows (workspace_id IS NULL) of branding, blueprints and blueprint_versions are hidden from the
-- tenant policies (migrationlint refuses any app-role policy but the canonical one). 20261210050800 gave draqen_definer a read policy and SELECT on them. These two
-- definer functions are the read path for tenants. They sit in the platform module and not in config because a config file must be newer than 20261210050900 and
-- that hour band belongs to lane B; the bodies are plpgsql, so nothing is resolved before the config tables exist (the module runs after platform).
--  * config.branding_public(workspace) -> jsonb (data-model 03 3.24): the EFFECTIVE public projection {app_name, accent_color, tokens, logo_file_id, logo_dark_file_id,
--    favicon_file_id, footer_i18n}: the attribute of the workspace row when not NULL, else of the instance row, else null (the code default is the caller's). No email
--    templates, no contrast report, no legal text. It takes the workspace as data-model 03 fixes, but only answers for the context workspace (app.workspace_id, a bug
--    guard like ws_isolation): another or no workspace is 42501. A caller that resolves the workspace first (auth.resolve_kb_site by host) sets the context and then
--    calls it; a definer function may not change the context itself (definerlint refuses set_config in a body).
--  * config.list_blueprints() (3.20): the blueprints visible to the context workspace, the instance rows (built-in) and its own, ordered instance first then by key.
--    No context: 42501. Identity only, never the content of a version.
-- EXECUTE for draqen_app (the owner holds it by ownership); nothing for PUBLIC. Privileges are set before the ownership change (the 20260101000758 pattern).
-- +goose Up
CREATE SCHEMA IF NOT EXISTS config;

CREATE FUNCTION config.branding_public(p_workspace uuid) RETURNS jsonb
LANGUAGE plpgsql VOLATILE SECURITY DEFINER SET search_path = pg_catalog, pg_temp AS $f$
DECLARE
  v_ws uuid := nullif(current_setting('app.workspace_id', true), '')::uuid;
  v_w record;
  v_i record;
BEGIN
  IF p_workspace IS NULL OR p_workspace = '00000000-0000-0000-0000-000000000000'::uuid THEN
    RAISE EXCEPTION 'config.branding_public: a workspace is required' USING ERRCODE = '22023';
  END IF;
  IF v_ws IS NULL OR v_ws <> p_workspace THEN
    RAISE EXCEPTION 'config.branding_public: the workspace is not the context workspace' USING ERRCODE = '42501';
  END IF;
  SELECT * INTO v_i FROM public.branding b WHERE b.workspace_id IS NULL;
  SELECT * INTO v_w FROM public.branding b WHERE b.workspace_id = p_workspace;
  RETURN jsonb_build_object(
    'app_name', coalesce(v_w.app_name, v_i.app_name),
    'accent_color', coalesce(v_w.accent_color, v_i.accent_color),
    'tokens', coalesce(v_w.tokens, v_i.tokens),
    'logo_file_id', coalesce(v_w.logo_file_id, v_i.logo_file_id),
    'logo_dark_file_id', coalesce(v_w.logo_dark_file_id, v_i.logo_dark_file_id),
    'favicon_file_id', coalesce(v_w.favicon_file_id, v_i.favicon_file_id),
    'footer_i18n', coalesce(v_w.footer_i18n, v_i.footer_i18n));
END
$f$;

CREATE FUNCTION config.list_blueprints() RETURNS TABLE (id uuid, workspace_id uuid, key text, name_i18n jsonb, description_i18n jsonb, source text, source_url text,
  is_builtin boolean, latest_version int, archived_at timestamptz, created_at timestamptz)
LANGUAGE plpgsql STABLE SECURITY DEFINER SET search_path = pg_catalog, pg_temp AS $f$
DECLARE
  v_ws uuid := nullif(current_setting('app.workspace_id', true), '')::uuid;
BEGIN
  IF v_ws IS NULL OR v_ws = '00000000-0000-0000-0000-000000000000'::uuid THEN
    RAISE EXCEPTION 'config.list_blueprints: no workspace context' USING ERRCODE = '42501';
  END IF;
  RETURN QUERY SELECT b.id, b.workspace_id, b.key, b.name_i18n, b.description_i18n, b.source, b.source_url, b.is_builtin, b.latest_version, b.archived_at, b.created_at
    FROM public.blueprints b WHERE b.workspace_id IS NULL OR b.workspace_id = v_ws
    ORDER BY (b.workspace_id IS NOT NULL), b.key;
END
$f$;

REVOKE ALL ON FUNCTION config.branding_public(uuid), config.list_blueprints() FROM PUBLIC;
GRANT EXECUTE ON FUNCTION config.branding_public(uuid), config.list_blueprints() TO draqen_app;

GRANT CREATE ON SCHEMA config TO draqen_definer;
ALTER FUNCTION config.branding_public(uuid) OWNER TO draqen_definer;
ALTER FUNCTION config.list_blueprints() OWNER TO draqen_definer;
REVOKE CREATE ON SCHEMA config FROM draqen_definer;
