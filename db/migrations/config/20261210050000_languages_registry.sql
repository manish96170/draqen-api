-- +module: config
-- +phase: expand
-- Owner: F03 (F03-37, data-model 03 section 12 step 1). The first file of module config: the schema config, the languages registry (3.27) with its eight seed rows (P7,
-- D-i18n-2) and the shared helpers of the module.
-- NOT created here: setting_defs and settings (F00-U96, platform), config_epochs, config_drafts and config_versions (F00-U105, platform).
-- config.bump(ws, kind) is the SQL helper of design note 5.6: SECURITY INVOKER, so the caller's privileges and the forced ws_isolation policy of config_epochs apply (draqen_app is
-- the only writer of that table). The eight kinds are a fixed allowlist, one static UPDATE each, never format() or EXECUTE. Coded errors: 22023 unknown or NULL kind, 42501 a
-- workspace other than the context (or no context), P0002 no epoch row for the workspace (config.Init creates it with the workspace). The realtime event is NOT part of the function.
-- Shared helpers: the tenant RLS template is the DEC-1 policy text that file 20261210050800 (rls_and_grants) applies to every tenant table of the module, literally; there is no
-- function that creates policies (it would need dynamic SQL). config.sort_key_collation_violations() is the sort_key collation check: it lists every sort_key column of the
-- database whose collation is not "C" (ADR-009, fractional index keys); the dbtest of the unit requires an empty result.
-- Seeds: the eight languages of P7 (en, en-AU, en-GB, en-US, es, es-MX, fr, fr-CA). catalog_version and completeness_pct come from the shipped i18n catalogues, which do not exist
-- yet: catalog_version is '1.0.0' and completeness_pct is 100 for en and 0 for the others (OPEN item of the PR).
-- fallback_code: a trigger refuses a cycle and a chain longer than two links (lang -> fallback -> fallback).
-- Grants: draqen_app reads languages (no RLS, no write path for any runtime role; seeded by migrations); USAGE on schema config for draqen_app and draqen_worker.
-- +goose Up
CREATE SCHEMA IF NOT EXISTS config;

CREATE TABLE languages (
  code text NOT NULL,
  name_en text NOT NULL,
  name_native text NOT NULL,
  rtl boolean NOT NULL DEFAULT false,
  is_enabled boolean NOT NULL DEFAULT true,
  fallback_code text,
  catalog_version text NOT NULL,
  completeness_pct smallint NOT NULL DEFAULT 0,
  sort_key text COLLATE "C" NOT NULL,
  PRIMARY KEY (code),
  FOREIGN KEY (fallback_code) REFERENCES languages (code)
);

CREATE FUNCTION config.trg_language_fallback() RETURNS trigger LANGUAGE plpgsql SET search_path = pg_catalog, public AS $f$
DECLARE
  v_cur text := NEW.fallback_code;
  v_depth int := 0;
BEGIN
  WHILE v_cur IS NOT NULL LOOP
    IF v_cur = NEW.code THEN
      RAISE EXCEPTION 'the fallback chain of language % has a cycle', NEW.code USING ERRCODE = '23514';
    END IF;
    v_depth := v_depth + 1;
    IF v_depth > 2 THEN
      RAISE EXCEPTION 'the fallback chain of language % is longer than 2' , NEW.code USING ERRCODE = '23514';
    END IF;
    SELECT l.fallback_code INTO v_cur FROM public.languages l WHERE l.code = v_cur;
  END LOOP;
  RETURN NEW;
END
$f$;
CREATE TRIGGER trg_language_fallback BEFORE INSERT OR UPDATE OF fallback_code ON languages FOR EACH ROW EXECUTE FUNCTION config.trg_language_fallback();

INSERT INTO languages (code, name_en, name_native, rtl, is_enabled, fallback_code, catalog_version, completeness_pct, sort_key) VALUES
  ('en', 'English', 'English', false, true, NULL, '1.0.0', 100, 'a'),
  ('es', 'Spanish', 'Espanol', false, true, NULL, '1.0.0', 0, 'e'),
  ('fr', 'French', 'Francais', false, true, NULL, '1.0.0', 0, 'g');
INSERT INTO languages (code, name_en, name_native, rtl, is_enabled, fallback_code, catalog_version, completeness_pct, sort_key) VALUES
  ('en-AU', 'English (Australia)', 'English (Australia)', false, true, 'en', '1.0.0', 0, 'b'),
  ('en-GB', 'English (United Kingdom)', 'English (United Kingdom)', false, true, 'en', '1.0.0', 0, 'c'),
  ('en-US', 'English (United States)', 'English (United States)', false, true, 'en', '1.0.0', 0, 'd'),
  ('es-MX', 'Spanish (Mexico)', 'Espanol (Mexico)', false, true, 'es', '1.0.0', 0, 'f'),
  ('fr-CA', 'French (Canada)', 'Francais (Canada)', false, true, 'fr', '1.0.0', 0, 'h');

CREATE FUNCTION config.bump(ws uuid, kind text) RETURNS void LANGUAGE plpgsql SECURITY INVOKER SET search_path = pg_catalog, pg_temp AS $f$
DECLARE
  v_ctx uuid := nullif(current_setting('app.workspace_id', true), '')::uuid;
  v_rows bigint;
BEGIN
  IF kind IS NULL OR kind NOT IN ('fields', 'workflow', 'terminology', 'settings', 'branding', 'regional', 'roles', 'rules') THEN
    RAISE EXCEPTION 'config.bump: unknown epoch kind' USING ERRCODE = '22023';
  END IF;
  IF ws IS NULL OR v_ctx IS NULL OR ws <> v_ctx THEN
    RAISE EXCEPTION 'config.bump: the workspace is not the context workspace' USING ERRCODE = '42501';
  END IF;
  CASE kind
    WHEN 'fields' THEN UPDATE public.config_epochs SET fields_epoch = fields_epoch + 1, updated_at = now() WHERE workspace_id = ws;
    WHEN 'workflow' THEN UPDATE public.config_epochs SET workflow_epoch = workflow_epoch + 1, updated_at = now() WHERE workspace_id = ws;
    WHEN 'terminology' THEN UPDATE public.config_epochs SET terminology_epoch = terminology_epoch + 1, updated_at = now() WHERE workspace_id = ws;
    WHEN 'settings' THEN UPDATE public.config_epochs SET settings_epoch = settings_epoch + 1, updated_at = now() WHERE workspace_id = ws;
    WHEN 'branding' THEN UPDATE public.config_epochs SET branding_epoch = branding_epoch + 1, updated_at = now() WHERE workspace_id = ws;
    WHEN 'regional' THEN UPDATE public.config_epochs SET regional_epoch = regional_epoch + 1, updated_at = now() WHERE workspace_id = ws;
    WHEN 'roles' THEN UPDATE public.config_epochs SET roles_epoch = roles_epoch + 1, updated_at = now() WHERE workspace_id = ws;
    WHEN 'rules' THEN UPDATE public.config_epochs SET rules_epoch = rules_epoch + 1, updated_at = now() WHERE workspace_id = ws;
  END CASE;
  GET DIAGNOSTICS v_rows = ROW_COUNT;
  IF v_rows = 0 THEN
    RAISE EXCEPTION 'config.bump: no epoch row for the workspace' USING ERRCODE = 'P0002';
  END IF;
END
$f$;

CREATE FUNCTION config.sort_key_collation_violations() RETURNS TABLE (table_name text, column_name text, collation_name text) LANGUAGE sql STABLE SET search_path = pg_catalog, pg_temp AS $f$
  SELECT c.oid::regclass::text, a.attname::text, coalesce(co.collname, 'default')::text
  FROM pg_catalog.pg_attribute a
  JOIN pg_catalog.pg_class c ON c.oid = a.attrelid
  JOIN pg_catalog.pg_namespace n ON n.oid = c.relnamespace
  LEFT JOIN pg_catalog.pg_collation co ON co.oid = a.attcollation
  WHERE a.attname = 'sort_key' AND a.attnum > 0 AND NOT a.attisdropped AND c.relkind IN ('r', 'p')
    AND n.nspname NOT LIKE 'pg\_%' AND n.nspname <> 'information_schema' AND coalesce(co.collname, 'default') <> 'C'
$f$;

REVOKE ALL ON languages FROM PUBLIC;
REVOKE ALL ON FUNCTION config.trg_language_fallback(), config.bump(uuid, text), config.sort_key_collation_violations() FROM PUBLIC;
GRANT USAGE ON SCHEMA config TO draqen_app, draqen_worker;
GRANT SELECT ON languages TO draqen_app;
GRANT EXECUTE ON FUNCTION config.bump(uuid, text) TO draqen_app;
