-- +module: config
-- +phase: expand
-- Owner: F03 (F03-37, data-model 03 section 12 step 8). terminology (3.19), workspace_regional (3.26), workspace_languages (3.28), custom_domains (3.25) and branding (3.24)
-- with its instance row.
-- Foreign keys created here: the language columns to languages (step 1), workspace_id to workspaces. NOT created here (module issues adds them NOT VALID, then VALIDATE):
-- branding.logo_file_id, logo_dark_file_id and favicon_file_id to files.
-- Tables with a natural key and no id (terminology, workspace_regional, workspace_languages): surrogate id with a gen_random_uuid() default, never read, for UNIQUE (workspace_id, id).
-- workspace_regional: business hours are not stored here (R10). The default language must be enabled in workspace_languages and an enabled default cannot be disabled or removed:
-- two DEFERRABLE INITIALLY DEFERRED constraint triggers (a workspace creates both rows in one transaction, in any order). timezone must be an IANA name known to the database
-- (pg_timezone_names), checked by a trigger (3.26).
-- custom_domains.hostname is citext, lower case, a fully qualified domain name (labels of letters, digits and hyphens, at most 253 characters; the exact pattern is an OPEN item:
-- 3.25 says only "CHECK format"), globally unique. resolve_custom_domain() is in the rls_and_grants file.
-- branding: one row per workspace (unique workspace_id) and a single instance row (partial unique on scope); the instance row is seeded here with every attribute NULL (inherit the
-- code defaults) before row level security is enabled in the rls_and_grants file. Tenants never see or write instance rows (the ws_isolation policy); see the policy file.
-- Grants (draqen_app only): terms are read, written and reset (DELETE); the regional row and the language list are read, created and edited; domains are read, created, edited
-- (hostname is immutable) and removed; branding is read, created and edited (no DELETE).
-- +goose Up
CREATE TABLE terminology (
  workspace_id uuid NOT NULL,
  term_key text NOT NULL,
  language text NOT NULL,
  singular text NOT NULL,
  plural text NOT NULL,
  forms jsonb,
  updated_by_id uuid,
  created_at timestamptz NOT NULL DEFAULT now(),
  id uuid NOT NULL DEFAULT gen_random_uuid(),
  PRIMARY KEY (workspace_id, term_key, language),
  UNIQUE (workspace_id, id),
  FOREIGN KEY (workspace_id) REFERENCES workspaces (id) ON DELETE CASCADE,
  CONSTRAINT fk_terminology_language FOREIGN KEY (language) REFERENCES languages (code),
  CHECK (term_key IN ('issue', 'sub_issue', 'team', 'project', 'milestone', 'cycle', 'customer', 'label', 'component', 'version', 'workspace', 'status', 'priority', 'resolution')),
  CHECK (char_length(singular) BETWEEN 1 AND 60),
  CHECK (char_length(plural) BETWEEN 1 AND 60)
);

CREATE TABLE workspace_languages (
  workspace_id uuid NOT NULL,
  language_code text NOT NULL,
  is_enabled boolean NOT NULL DEFAULT true,
  sort_key text COLLATE "C" NOT NULL,
  id uuid NOT NULL DEFAULT gen_random_uuid(),
  PRIMARY KEY (workspace_id, language_code),
  UNIQUE (workspace_id, id),
  FOREIGN KEY (workspace_id) REFERENCES workspaces (id) ON DELETE CASCADE,
  CONSTRAINT fk_workspace_languages_language_code FOREIGN KEY (language_code) REFERENCES languages (code)
);

CREATE TABLE workspace_regional (
  workspace_id uuid NOT NULL,
  default_language text NOT NULL DEFAULT 'en',
  timezone text NOT NULL DEFAULT 'UTC',
  formats jsonb NOT NULL DEFAULT '{"v": 1, "date": "locale", "time": "24h", "number_locale": "locale", "datetime_pattern": null}',
  first_weekday smallint NOT NULL DEFAULT 1,
  working_days smallint[] NOT NULL DEFAULT '{1,2,3,4,5}',
  version int NOT NULL DEFAULT 1,
  created_at timestamptz NOT NULL DEFAULT now(),
  updated_at timestamptz NOT NULL DEFAULT now(),
  id uuid NOT NULL DEFAULT gen_random_uuid(),
  PRIMARY KEY (workspace_id),
  UNIQUE (workspace_id, id),
  FOREIGN KEY (workspace_id) REFERENCES workspaces (id) ON DELETE CASCADE,
  CONSTRAINT fk_workspace_regional_default_language FOREIGN KEY (default_language) REFERENCES languages (code),
  CHECK (first_weekday BETWEEN 0 AND 6),
  CHECK (working_days <@ ARRAY[0, 1, 2, 3, 4, 5, 6]::smallint[]),
  CHECK (jsonb_typeof(formats) = 'object'),
  CHECK (coalesce(formats ->> 'date', 'locale') IN ('locale', 'YYYY-MM-DD', 'DD/MM/YYYY', 'MM/DD/YYYY')),
  CHECK (coalesce(formats ->> 'time', 'locale') IN ('locale', '12h', '24h'))
);

CREATE TABLE custom_domains (
  id uuid NOT NULL,
  workspace_id uuid NOT NULL,
  hostname citext NOT NULL,
  purpose text NOT NULL DEFAULT 'app',
  verification_method text NOT NULL DEFAULT 'txt',
  verification_token text NOT NULL,
  status text NOT NULL DEFAULT 'pending',
  last_check_at timestamptz,
  verified_at timestamptz,
  failure_reason text,
  certificate_arn text,
  cors_allowed boolean NOT NULL DEFAULT true,
  created_at timestamptz NOT NULL DEFAULT now(),
  PRIMARY KEY (id),
  UNIQUE (workspace_id, id),
  UNIQUE (hostname),
  FOREIGN KEY (workspace_id) REFERENCES workspaces (id) ON DELETE CASCADE,
  CHECK (hostname::text = lower(hostname::text) AND char_length(hostname::text) <= 253
    AND hostname::text ~ '^([a-z0-9]([a-z0-9-]{0,61}[a-z0-9])?\.)+([a-z]{2,63}|xn--[a-z0-9-]{1,59})$'),
  CHECK (purpose IN ('app', 'customer_links', 'email')),
  CHECK (verification_method IN ('txt', 'cname')),
  CHECK (status IN ('pending', 'verified', 'cert_pending', 'active', 'failed', 'disabled'))
);
CREATE INDEX ix_custom_domains_status ON custom_domains (workspace_id, status);
CREATE INDEX ix_custom_domains_poller ON custom_domains (status, last_check_at) WHERE status IN ('pending', 'cert_pending');

CREATE TABLE branding (
  id uuid NOT NULL,
  scope text NOT NULL,
  workspace_id uuid,
  app_name text,
  logo_file_id uuid,
  logo_dark_file_id uuid,
  favicon_file_id uuid,
  logo_url text,
  logo_dark_url text,
  favicon_url text,
  accent_color text,
  tokens jsonb,
  allow_follow_host_theme boolean,
  email_templates jsonb,
  footer_i18n jsonb,
  legal_i18n jsonb,
  contrast_report jsonb,
  version int NOT NULL DEFAULT 1,
  created_at timestamptz NOT NULL DEFAULT now(),
  updated_at timestamptz NOT NULL DEFAULT now(),
  PRIMARY KEY (id),
  UNIQUE (workspace_id, id),
  UNIQUE (workspace_id),
  FOREIGN KEY (workspace_id) REFERENCES workspaces (id) ON DELETE CASCADE,
  CHECK (scope IN ('instance', 'workspace')),
  CHECK ((scope = 'instance') = (workspace_id IS NULL)),
  CHECK (accent_color IS NULL OR accent_color ~ '^#[0-9A-Fa-f]{6}$'),
  CHECK (footer_i18n IS NULL OR jsonb_typeof(footer_i18n) = 'object')
);
CREATE UNIQUE INDEX uq_branding_instance ON branding (scope) WHERE scope = 'instance';
CREATE INDEX ix_branding_logo_file_id ON branding (workspace_id, logo_file_id) WHERE logo_file_id IS NOT NULL;
CREATE INDEX ix_branding_logo_dark_file_id ON branding (workspace_id, logo_dark_file_id) WHERE logo_dark_file_id IS NOT NULL;
CREATE INDEX ix_branding_favicon_file_id ON branding (workspace_id, favicon_file_id) WHERE favicon_file_id IS NOT NULL;

INSERT INTO branding (id, scope, workspace_id) VALUES (gen_random_uuid(), 'instance', NULL);

CREATE FUNCTION config.trg_regional_timezone() RETURNS trigger LANGUAGE plpgsql SET search_path = pg_catalog, public AS $f$
BEGIN
  IF NOT EXISTS (SELECT 1 FROM pg_catalog.pg_timezone_names z WHERE z.name = NEW.timezone) THEN
    RAISE EXCEPTION 'timezone % is not an IANA time zone name', NEW.timezone USING ERRCODE = '23514';
  END IF;
  RETURN NEW;
END
$f$;
CREATE TRIGGER trg_regional_timezone BEFORE INSERT OR UPDATE OF timezone ON workspace_regional FOR EACH ROW EXECUTE FUNCTION config.trg_regional_timezone();

CREATE FUNCTION config.trg_regional_default_language() RETURNS trigger LANGUAGE plpgsql SET search_path = pg_catalog, public AS $f$
BEGIN
  IF NOT EXISTS (SELECT 1 FROM public.workspace_languages l WHERE l.workspace_id = NEW.workspace_id AND l.language_code = NEW.default_language AND l.is_enabled) THEN
    RAISE EXCEPTION 'the default language % must be enabled for the workspace', NEW.default_language USING ERRCODE = '23514';
  END IF;
  RETURN NULL;
END
$f$;
CREATE CONSTRAINT TRIGGER trg_regional_default_language AFTER INSERT OR UPDATE OF default_language ON workspace_regional DEFERRABLE INITIALLY DEFERRED FOR EACH ROW EXECUTE FUNCTION config.trg_regional_default_language();

CREATE FUNCTION config.trg_language_keeps_default() RETURNS trigger LANGUAGE plpgsql SET search_path = pg_catalog, public AS $f$
BEGIN
  IF EXISTS (SELECT 1 FROM public.workspace_regional r WHERE r.workspace_id = OLD.workspace_id AND r.default_language = OLD.language_code)
    AND NOT EXISTS (SELECT 1 FROM public.workspace_languages l WHERE l.workspace_id = OLD.workspace_id AND l.language_code = OLD.language_code AND l.is_enabled) THEN
    RAISE EXCEPTION 'the default language % cannot be disabled or removed', OLD.language_code USING ERRCODE = '23514';
  END IF;
  RETURN NULL;
END
$f$;
CREATE CONSTRAINT TRIGGER trg_language_keeps_default AFTER UPDATE OF is_enabled, language_code OR DELETE ON workspace_languages DEFERRABLE INITIALLY DEFERRED FOR EACH ROW EXECUTE FUNCTION config.trg_language_keeps_default();

CREATE TRIGGER touch_updated_at BEFORE UPDATE ON workspace_regional FOR EACH ROW EXECUTE FUNCTION set_updated_at();
CREATE TRIGGER touch_updated_at BEFORE UPDATE ON branding FOR EACH ROW EXECUTE FUNCTION set_updated_at();

REVOKE ALL ON terminology, workspace_languages, workspace_regional, custom_domains, branding FROM PUBLIC;
REVOKE ALL ON FUNCTION config.trg_regional_timezone(), config.trg_regional_default_language(), config.trg_language_keeps_default() FROM PUBLIC;
GRANT SELECT ON terminology TO draqen_app;
GRANT INSERT ON terminology TO draqen_app;
GRANT UPDATE (singular, plural, forms, updated_by_id) ON terminology TO draqen_app;
GRANT DELETE ON terminology TO draqen_app;
GRANT SELECT ON workspace_languages TO draqen_app;
GRANT INSERT ON workspace_languages TO draqen_app;
GRANT UPDATE (is_enabled, sort_key) ON workspace_languages TO draqen_app;
GRANT SELECT ON workspace_regional TO draqen_app;
GRANT INSERT ON workspace_regional TO draqen_app;
GRANT UPDATE (default_language, timezone, formats, first_weekday, working_days, version, updated_at) ON workspace_regional TO draqen_app;
GRANT SELECT ON custom_domains TO draqen_app;
GRANT INSERT ON custom_domains TO draqen_app;
GRANT UPDATE (purpose, verification_method, verification_token, status, last_check_at, verified_at, failure_reason, certificate_arn, cors_allowed) ON custom_domains TO draqen_app;
GRANT DELETE ON custom_domains TO draqen_app;
GRANT SELECT ON branding TO draqen_app;
GRANT INSERT ON branding TO draqen_app;
GRANT UPDATE (app_name, logo_file_id, logo_dark_file_id, favicon_file_id, logo_url, logo_dark_url, favicon_url, accent_color, tokens, allow_follow_host_theme, email_templates, footer_i18n, legal_i18n, contrast_report, version, updated_at) ON branding TO draqen_app;
