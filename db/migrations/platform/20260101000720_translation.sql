-- +module: platform
-- +phase: expand
-- Owner: F00 (U112). The six translation tables of data-model 06 section 15 (15.1 to 15.6): glossaries, glossary_entries, translation_providers,
-- translation_settings, translation_cache, translation_usage. Additive: nothing existing is altered. All six are tenant tables: ENABLE and FORCE RLS with the
-- DEC-1 ws_isolation policy and UNIQUE (workspace_id, id).
-- Ids of glossaries, entries and providers have no default: callers supply UUIDv7. The three tables keyed by their natural key (translation_settings: workspace_id,
-- translation_cache: (workspace_id, key), translation_usage: (workspace_id, month, provider)) get a surrogate id with a gen_random_uuid() default, never read,
-- only because migrationlint requires UNIQUE (workspace_id, id) on every tenant table (the same open convention question as U81 and U105; owner decision pending).
-- Foreign keys follow docs ddl 06: glossary_entries -> glossaries (composite, NO ACTION as the DDL line has it; data-model 15.2 says ON DELETE CASCADE, DDL wins).
-- Deferred foreign keys, with the unit that must add each (rule of docs db/migrations-order.md: the later migration adds a FK whose target is created later):
-- glossaries.team_id -> teams (workspace_id, id): F02-48 (identity base migrations, creates teams); glossaries.customer_id -> customers (workspace_id, id): F14-U-44
-- (service desk base migrations, creates customers); both are in docs ddl 06 and their FK-support indexes are created here. No ordering guarantee exists yet: neither
-- unit is merged and nothing depends on U112, so each must list U112 as a dependency and add the FK with NOT VALID then VALIDATE. translation_settings.workspace_id has
-- NO foreign key by design (data-model 15.4 "No FK (by design)"): the tenant root is not referenced, the row is created by the workspace bootstrap.
-- Not created: the gin (term_normalized gin_trgm_ops) admin-search index of 15.2 (needs the pg_trgm extension, which no migration of this tree installs; OPEN).
-- glossaries.created_by_id (the ACTOR line of 15.1) is not created: the DDL and the column list of the extracted schema do not have it (OPEN).
-- set_updated_at() is the helper named in 00-conventions (0001_roles_grants_helpers); defined here with CREATE OR REPLACE so that the later helper migration or
-- the other U112 files can define it again without a conflict.
-- Grants (draqen_app only, nothing for PUBLIC or any other role). Glossaries, entries and providers are read, created, updated (identity columns never) and
-- deleted; settings are read, created and updated (never deleted by the app); the cache is read, created, updated (hit counters and the stored translation)
-- and deleted (idle purge); the usage breakdown is read, created and updated (batched flush) and deleted (25 month retention).
-- +goose Up

CREATE OR REPLACE FUNCTION set_updated_at() RETURNS trigger LANGUAGE plpgsql SET search_path = pg_catalog AS $f$
BEGIN
  NEW.updated_at := now();
  RETURN NEW;
END
$f$;

CREATE TABLE glossaries (
  id uuid NOT NULL,
  workspace_id uuid NOT NULL,
  name text NOT NULL,
  scope text NOT NULL DEFAULT 'workspace' CHECK (scope IN ('workspace', 'team', 'customer')),
  team_id uuid,
  customer_id uuid,
  version int NOT NULL DEFAULT 1 CHECK (version >= 1),
  is_enabled boolean NOT NULL DEFAULT true,
  created_at timestamptz NOT NULL DEFAULT now(),
  updated_at timestamptz NOT NULL DEFAULT now(),
  PRIMARY KEY (id),
  UNIQUE (workspace_id, id),
  CHECK ((scope = 'team') = (team_id IS NOT NULL)),
  CHECK ((scope = 'customer') = (customer_id IS NOT NULL))
);
CREATE UNIQUE INDEX ux_glossaries_scope ON glossaries (workspace_id, scope, coalesce(team_id, customer_id, '00000000-0000-0000-0000-000000000000'::uuid));
CREATE INDEX ix_glossaries_customer_id ON glossaries (workspace_id, customer_id) WHERE customer_id IS NOT NULL;
CREATE INDEX ix_glossaries_team_id ON glossaries (workspace_id, team_id) WHERE team_id IS NOT NULL;

CREATE TABLE glossary_entries (
  id uuid NOT NULL,
  workspace_id uuid NOT NULL,
  glossary_id uuid NOT NULL,
  source_lang text NOT NULL,
  term text NOT NULL CHECK (char_length(term) BETWEEN 1 AND 500),
  term_normalized text NOT NULL,
  match_mode text NOT NULL DEFAULT 'word' CHECK (match_mode IN ('exact', 'case_insensitive', 'word', 'regex')),
  action text NOT NULL DEFAULT 'keep' CHECK (action IN ('keep', 'replace')),
  replacements jsonb NOT NULL DEFAULT '{}'::jsonb,
  notes text,
  is_phrase boolean GENERATED ALWAYS AS (term ~ '\s') STORED,
  priority smallint NOT NULL DEFAULT 100,
  created_at timestamptz NOT NULL DEFAULT now(),
  updated_at timestamptz NOT NULL DEFAULT now(),
  PRIMARY KEY (id),
  UNIQUE (workspace_id, id),
  UNIQUE (glossary_id, source_lang, term_normalized, match_mode),
  CHECK (action = 'keep' OR replacements <> '{}'::jsonb),
  FOREIGN KEY (workspace_id, glossary_id) REFERENCES glossaries (workspace_id, id)
);
CREATE INDEX ix_glossary_entries_lang ON glossary_entries (glossary_id, source_lang);

CREATE TABLE translation_providers (
  id uuid NOT NULL,
  workspace_id uuid NOT NULL,
  provider text NOT NULL CHECK (provider IN ('libretranslate', 'google', 'aws_translate', 'deepl', 'bedrock')),
  name text NOT NULL,
  priority smallint NOT NULL DEFAULT 100,
  config jsonb NOT NULL DEFAULT '{}'::jsonb,
  config_enc bytea,
  config_dek_wrapped bytea,
  config_kek_id text,
  native_glossaries jsonb NOT NULL DEFAULT '{}'::jsonb,
  monthly_char_cap bigint CHECK (monthly_char_cap >= 0),
  hard_cap boolean NOT NULL DEFAULT true,
  is_enabled boolean NOT NULL DEFAULT true,
  status text NOT NULL DEFAULT 'untested' CHECK (status IN ('untested', 'ok', 'error')),
  last_tested_at timestamptz,
  created_at timestamptz NOT NULL DEFAULT now(),
  updated_at timestamptz NOT NULL DEFAULT now(),
  PRIMARY KEY (id),
  UNIQUE (workspace_id, id)
);
CREATE UNIQUE INDEX ux_translation_providers_name ON translation_providers (workspace_id, provider, lower(name));

CREATE TABLE translation_settings (
  workspace_id uuid NOT NULL,
  id uuid NOT NULL DEFAULT gen_random_uuid(),
  external_providers_allowed boolean NOT NULL DEFAULT true,
  auto_mode_allowed boolean NOT NULL DEFAULT true,
  max_auto_requests_per_hour int NOT NULL DEFAULT 600 CHECK (max_auto_requests_per_hour >= 0),
  cache_idle_days int NOT NULL DEFAULT 90 CHECK (cache_idle_days >= 1),
  detect_language boolean NOT NULL DEFAULT true,
  created_at timestamptz NOT NULL DEFAULT now(),
  updated_at timestamptz NOT NULL DEFAULT now(),
  PRIMARY KEY (workspace_id),
  UNIQUE (workspace_id, id)
);

CREATE TABLE translation_cache (
  workspace_id uuid NOT NULL,
  key bytea NOT NULL,
  id uuid NOT NULL DEFAULT gen_random_uuid(),
  source_lang text NOT NULL,
  target_lang text NOT NULL,
  provider text NOT NULL,
  translated_text text NOT NULL,
  applied_terms jsonb NOT NULL DEFAULT '[]'::jsonb,
  glossary_versions jsonb NOT NULL DEFAULT '{}'::jsonb,
  glossary_applied boolean NOT NULL DEFAULT true,
  segment_kind text NOT NULL DEFAULT 'block' CHECK (segment_kind IN ('block', 'run')),
  chars int NOT NULL CHECK (chars >= 0),
  hits int NOT NULL DEFAULT 0 CHECK (hits >= 0),
  last_hit_at timestamptz NOT NULL DEFAULT now(),
  created_at timestamptz NOT NULL DEFAULT now(),
  PRIMARY KEY (workspace_id, key),
  UNIQUE (workspace_id, id)
);
CREATE INDEX ix_translation_cache_idle ON translation_cache (workspace_id, last_hit_at);
CREATE INDEX ix_translation_cache_unapplied ON translation_cache (workspace_id, glossary_applied) WHERE glossary_applied = false;

CREATE TABLE translation_usage (
  workspace_id uuid NOT NULL,
  month date NOT NULL,
  provider text NOT NULL,
  id uuid NOT NULL DEFAULT gen_random_uuid(),
  chars_translated bigint NOT NULL CHECK (chars_translated >= 0),
  requests int NOT NULL CHECK (requests >= 0),
  cache_hits int NOT NULL CHECK (cache_hits >= 0),
  cache_hit_chars bigint NOT NULL CHECK (cache_hit_chars >= 0),
  failures int NOT NULL CHECK (failures >= 0),
  cost_micros bigint CHECK (cost_micros >= 0),
  PRIMARY KEY (workspace_id, month, provider),
  UNIQUE (workspace_id, id)
);

ALTER TABLE glossaries ENABLE ROW LEVEL SECURITY;
ALTER TABLE glossaries FORCE ROW LEVEL SECURITY;
CREATE POLICY ws_isolation ON glossaries USING (workspace_id = nullif(current_setting('app.workspace_id', true), '')::uuid) WITH CHECK (workspace_id = nullif(current_setting('app.workspace_id', true), '')::uuid);
ALTER TABLE glossary_entries ENABLE ROW LEVEL SECURITY;
ALTER TABLE glossary_entries FORCE ROW LEVEL SECURITY;
CREATE POLICY ws_isolation ON glossary_entries USING (workspace_id = nullif(current_setting('app.workspace_id', true), '')::uuid) WITH CHECK (workspace_id = nullif(current_setting('app.workspace_id', true), '')::uuid);
ALTER TABLE translation_providers ENABLE ROW LEVEL SECURITY;
ALTER TABLE translation_providers FORCE ROW LEVEL SECURITY;
CREATE POLICY ws_isolation ON translation_providers USING (workspace_id = nullif(current_setting('app.workspace_id', true), '')::uuid) WITH CHECK (workspace_id = nullif(current_setting('app.workspace_id', true), '')::uuid);
ALTER TABLE translation_settings ENABLE ROW LEVEL SECURITY;
ALTER TABLE translation_settings FORCE ROW LEVEL SECURITY;
CREATE POLICY ws_isolation ON translation_settings USING (workspace_id = nullif(current_setting('app.workspace_id', true), '')::uuid) WITH CHECK (workspace_id = nullif(current_setting('app.workspace_id', true), '')::uuid);
ALTER TABLE translation_cache ENABLE ROW LEVEL SECURITY;
ALTER TABLE translation_cache FORCE ROW LEVEL SECURITY;
CREATE POLICY ws_isolation ON translation_cache USING (workspace_id = nullif(current_setting('app.workspace_id', true), '')::uuid) WITH CHECK (workspace_id = nullif(current_setting('app.workspace_id', true), '')::uuid);
ALTER TABLE translation_usage ENABLE ROW LEVEL SECURITY;
ALTER TABLE translation_usage FORCE ROW LEVEL SECURITY;
CREATE POLICY ws_isolation ON translation_usage USING (workspace_id = nullif(current_setting('app.workspace_id', true), '')::uuid) WITH CHECK (workspace_id = nullif(current_setting('app.workspace_id', true), '')::uuid);

CREATE TRIGGER touch_updated_at BEFORE UPDATE ON glossaries FOR EACH ROW EXECUTE FUNCTION set_updated_at();
CREATE TRIGGER touch_updated_at BEFORE UPDATE ON glossary_entries FOR EACH ROW EXECUTE FUNCTION set_updated_at();
CREATE TRIGGER touch_updated_at BEFORE UPDATE ON translation_providers FOR EACH ROW EXECUTE FUNCTION set_updated_at();
CREATE TRIGGER touch_updated_at BEFORE UPDATE ON translation_settings FOR EACH ROW EXECUTE FUNCTION set_updated_at();

REVOKE ALL ON glossaries, glossary_entries, translation_providers, translation_settings, translation_cache, translation_usage FROM PUBLIC;
REVOKE ALL ON FUNCTION set_updated_at() FROM PUBLIC;

GRANT SELECT, INSERT, DELETE ON glossaries, glossary_entries, translation_providers TO draqen_app;
GRANT UPDATE (name, scope, team_id, customer_id, version, is_enabled, updated_at) ON glossaries TO draqen_app;
GRANT UPDATE (source_lang, term, term_normalized, match_mode, action, replacements, notes, priority, updated_at) ON glossary_entries TO draqen_app;
GRANT UPDATE (name, priority, config, config_enc, config_dek_wrapped, config_kek_id, native_glossaries, monthly_char_cap, hard_cap, is_enabled, status, last_tested_at, updated_at) ON translation_providers TO draqen_app;
GRANT SELECT, INSERT ON translation_settings TO draqen_app;
GRANT UPDATE (external_providers_allowed, auto_mode_allowed, max_auto_requests_per_hour, cache_idle_days, detect_language, updated_at) ON translation_settings TO draqen_app;
GRANT SELECT, INSERT, DELETE ON translation_cache, translation_usage TO draqen_app;
GRANT UPDATE (translated_text, applied_terms, glossary_versions, glossary_applied, segment_kind, chars, hits, last_hit_at) ON translation_cache TO draqen_app;
GRANT UPDATE (chars_translated, requests, cache_hits, cache_hit_chars, failures, cost_micros) ON translation_usage TO draqen_app;
