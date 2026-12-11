-- +module: desk
-- +phase: expand
-- Owner: F16 module (desk) (F14-44, data-model 05 section 13 step 7)
-- canned_response_categories (5.1), canned_responses (5.2), canned_response_translations (5.3), macros (5.4) and template_usage_daily (5.5). canned_response_translations has no workspace_id in the data
-- model; it gets one (and a surrogate id) for the tenant policy, with a composite key to its response. template_usage_daily keeps its documented key and gets a surrogate id; its team_key is the nil
-- UUID when the usage has no team. template_usage_daily is a counter written by a job: draqen_rollup is the sole writer, draqen_app reads.
-- Grants (draqen_app only): SELECT, INSERT, UPDATE and DELETE, except template_usage_daily (SELECT).
-- +goose Up
CREATE TABLE canned_response_categories (
  id uuid NOT NULL,
  workspace_id uuid NOT NULL,
  name jsonb NOT NULL,
  team_id uuid,
  sort_key text COLLATE "C" NOT NULL,
  archived_at timestamptz,
  created_at timestamptz NOT NULL DEFAULT now(),
  updated_at timestamptz NOT NULL DEFAULT now(),
  PRIMARY KEY (id),
  UNIQUE (workspace_id, id),
  FOREIGN KEY (workspace_id) REFERENCES workspaces (id) ON DELETE CASCADE,
  CHECK (jsonb_typeof(name) = 'object'),
  CONSTRAINT fk_canned_response_categories_team_id FOREIGN KEY (workspace_id, team_id) REFERENCES teams (workspace_id, id)
);
CREATE INDEX ix_canned_response_categories_team_id_sort_key ON canned_response_categories (workspace_id, team_id, sort_key) WHERE archived_at is null;
CREATE TRIGGER touch_updated_at BEFORE UPDATE ON canned_response_categories FOR EACH ROW EXECUTE FUNCTION set_updated_at();

CREATE TABLE canned_responses (
  id uuid NOT NULL,
  workspace_id uuid NOT NULL,
  scope text NOT NULL,
  team_id uuid,
  owner_id uuid,
  category_id uuid,
  title text NOT NULL,
  shortcut text,
  default_language text NOT NULL,
  merge_fields text[] NOT NULL DEFAULT '{}',
  visibility text NOT NULL DEFAULT 'external',
  is_active boolean NOT NULL DEFAULT true,
  usage_count int NOT NULL DEFAULT 0,
  last_used_at timestamptz,
  sort_key text COLLATE "C" NOT NULL,
  version int NOT NULL DEFAULT 1,
  archived_at timestamptz,
  created_at timestamptz NOT NULL DEFAULT now(),
  updated_at timestamptz NOT NULL DEFAULT now(),
  PRIMARY KEY (id),
  UNIQUE (workspace_id, id),
  FOREIGN KEY (workspace_id) REFERENCES workspaces (id) ON DELETE CASCADE,
  CHECK (scope IN ('workspace', 'team', 'personal')),
  CHECK ((scope = 'team') = (team_id IS NOT NULL)),
  CHECK (scope <> 'personal' OR owner_id IS NOT NULL),
  CHECK (char_length(title) BETWEEN 1 AND 120),
  CHECK (shortcut ~ '^[a-z0-9_-]{1,32}$'),
  CHECK (visibility IN ('external', 'internal')),
  CHECK (usage_count >= 0),
  CHECK (version >= 1),
  CONSTRAINT fk_canned_responses_category_id FOREIGN KEY (workspace_id, category_id) REFERENCES canned_response_categories (workspace_id, id) ON DELETE SET NULL (category_id),
  CONSTRAINT fk_canned_responses_team_id FOREIGN KEY (workspace_id, team_id) REFERENCES teams (workspace_id, id),
  CONSTRAINT fk_canned_responses_default_language FOREIGN KEY (default_language) REFERENCES languages (code),
  CONSTRAINT fk_canned_responses_owner_id FOREIGN KEY (owner_id) REFERENCES users (id)
);
CREATE INDEX ix_canned_responses_scope_team_id_sort_key ON canned_responses (workspace_id, scope, team_id, sort_key) WHERE archived_at is null and scope <> 'personal';
CREATE INDEX ix_canned_responses_owner_id_sort_key ON canned_responses (workspace_id, owner_id, sort_key) WHERE scope='personal' and archived_at is null;
CREATE INDEX ix_canned_responses_category_id ON canned_responses (category_id);
CREATE INDEX ix_canned_responses_shortcut ON canned_responses (workspace_id, shortcut);
CREATE UNIQUE INDEX ux_canned_responses_ws_shortcut ON canned_responses (workspace_id, shortcut) WHERE scope = 'workspace' AND shortcut IS NOT NULL AND archived_at IS NULL;
CREATE UNIQUE INDEX ux_canned_responses_team_shortcut ON canned_responses (workspace_id, team_id, shortcut) WHERE scope = 'team' AND shortcut IS NOT NULL AND archived_at IS NULL;
CREATE UNIQUE INDEX ux_canned_responses_personal_shortcut ON canned_responses (workspace_id, owner_id, shortcut) WHERE scope = 'personal' AND shortcut IS NOT NULL AND archived_at IS NULL;
CREATE INDEX ix_canned_responses_title_trgm ON canned_responses USING gin (title gin_trgm_ops);
CREATE TRIGGER touch_updated_at BEFORE UPDATE ON canned_responses FOR EACH ROW EXECUTE FUNCTION set_updated_at();

CREATE TABLE canned_response_translations (
  id uuid NOT NULL DEFAULT gen_random_uuid(),
  workspace_id uuid NOT NULL,
  canned_response_id uuid NOT NULL,
  language_code text NOT NULL,
  subject text,
  body_json jsonb NOT NULL,
  body_text text NOT NULL,
  is_machine_translated boolean NOT NULL DEFAULT false,
  PRIMARY KEY (canned_response_id, language_code),
  UNIQUE (workspace_id, id),
  FOREIGN KEY (workspace_id) REFERENCES workspaces (id) ON DELETE CASCADE,
  CONSTRAINT fk_canned_response_translations_canned_response_id FOREIGN KEY (workspace_id, canned_response_id) REFERENCES canned_responses (workspace_id, id) ON DELETE CASCADE,
  CONSTRAINT fk_canned_response_translations_language_code FOREIGN KEY (language_code) REFERENCES languages (code)
);

CREATE TABLE macros (
  id uuid NOT NULL,
  workspace_id uuid NOT NULL,
  scope text NOT NULL,
  team_id uuid,
  owner_id uuid,
  name text NOT NULL,
  description text,
  actions jsonb NOT NULL,
  shortcut text,
  is_active boolean NOT NULL DEFAULT true,
  is_valid boolean NOT NULL DEFAULT true,
  validation_errors jsonb,
  usage_count int NOT NULL DEFAULT 0,
  last_used_at timestamptz,
  sort_key text COLLATE "C" NOT NULL,
  version int NOT NULL DEFAULT 1,
  archived_at timestamptz,
  created_at timestamptz NOT NULL DEFAULT now(),
  updated_at timestamptz NOT NULL DEFAULT now(),
  PRIMARY KEY (id),
  UNIQUE (workspace_id, id),
  FOREIGN KEY (workspace_id) REFERENCES workspaces (id) ON DELETE CASCADE,
  CHECK (scope IN ('workspace', 'team', 'personal')),
  CHECK ((scope = 'team') = (team_id IS NOT NULL)),
  CHECK (scope <> 'personal' OR owner_id IS NOT NULL),
  CHECK (char_length(name) BETWEEN 1 AND 120),
  CHECK (jsonb_typeof(actions) = 'array'),
  CHECK (usage_count >= 0),
  CHECK (version >= 1),
  CONSTRAINT fk_macros_team_id FOREIGN KEY (workspace_id, team_id) REFERENCES teams (workspace_id, id),
  CONSTRAINT fk_macros_owner_id FOREIGN KEY (owner_id) REFERENCES users (id)
);
CREATE INDEX ix_macros_is_valid ON macros (workspace_id, is_valid) WHERE not is_valid;
CREATE INDEX ix_macros_team_id ON macros (workspace_id, team_id) WHERE team_id IS NOT NULL;
CREATE UNIQUE INDEX ux_macros_name ON macros (workspace_id, scope, team_id, owner_id, lower(name)) NULLS NOT DISTINCT WHERE archived_at IS NULL;
CREATE INDEX ix_macros_shared ON macros (workspace_id, scope, team_id, sort_key) WHERE archived_at IS NULL AND scope <> 'personal';
CREATE INDEX ix_macros_mine ON macros (workspace_id, owner_id, sort_key) WHERE scope = 'personal' AND archived_at IS NULL;
CREATE TRIGGER touch_updated_at BEFORE UPDATE ON macros FOR EACH ROW EXECUTE FUNCTION set_updated_at();

CREATE TABLE template_usage_daily (
  id uuid NOT NULL DEFAULT gen_random_uuid(),
  workspace_id uuid NOT NULL,
  entity_type text NOT NULL,
  entity_id uuid NOT NULL,
  day date NOT NULL,
  team_id uuid,
  user_id uuid NOT NULL,
  uses int NOT NULL DEFAULT 0,
  csat_sum int NOT NULL DEFAULT 0,
  csat_count int NOT NULL DEFAULT 0,
  team_key uuid NOT NULL DEFAULT '00000000-0000-0000-0000-000000000000',
  PRIMARY KEY (workspace_id, entity_type, entity_id, day, team_key, user_id),
  UNIQUE (workspace_id, id),
  FOREIGN KEY (workspace_id) REFERENCES workspaces (id) ON DELETE CASCADE,
  CHECK (entity_type IN ('canned_response', 'macro')),
  CHECK (uses >= 0),
  CHECK (csat_count >= 0)
);
CREATE INDEX ix_template_usage_daily_entity_type_day ON template_usage_daily (workspace_id, entity_type, day);

REVOKE ALL ON canned_response_categories, canned_responses, canned_response_translations, macros, template_usage_daily FROM PUBLIC;
GRANT SELECT, INSERT, UPDATE, DELETE ON canned_response_categories, canned_responses, canned_response_translations, macros TO draqen_app;
GRANT SELECT ON template_usage_daily TO draqen_app;
GRANT SELECT, INSERT, UPDATE, DELETE ON template_usage_daily TO draqen_rollup;
REVOKE INSERT, UPDATE, DELETE ON template_usage_daily FROM draqen_app;
