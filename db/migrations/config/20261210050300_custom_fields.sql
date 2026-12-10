-- +module: config
-- +phase: expand
-- Owner: F03 (F03-37, data-model 03 section 12 step 5). custom_field_defs (3.9), custom_field_options (3.10), field_configs (3.11) and effective_field_configs (3.12).
-- Foreign keys created here: the options and the layers to custom_field_defs, team_id to teams (identity). NOT created here (module issues adds them NOT VALID, then VALIDATE):
-- field_configs.issue_type_id and effective_field_configs.issue_type_id to issue_types.
-- Triggers: at most 200 non-archived custom fields per workspace (3.9; serialised by an advisory lock per workspace, the plan limit is the service), and an option belongs to a
-- field of type select or multiselect (3.10; a missing field is the job of the foreign key, so RLS refuses a row without a context first).
-- field_configs: level is the generated column of 3.11; the unique key is NULLS NOT DISTINCT over (workspace_id, builtin_key, custom_field_id, team_id, issue_type_id); exactly one
-- of builtin_key and custom_field_id; the status and category targets belong to required_mode = 'on_transition' only and are required there; a static default needs a value;
-- editable_by is present exactly when edit_mode is 'restricted'. The GIN index on required_status_ids is in the late index file.
-- effective_field_configs is a derived cache (never authoritative): computed_at, no updated_at.
-- Grants (draqen_app only): definitions and options are read, created and edited (archived, never deleted: keys are not reused); layers are read, created, edited and deleted
-- (a publish removes a layer reset to inherited); the cache is read, written and swept.
-- +goose Up
CREATE TABLE custom_field_defs (
  id uuid NOT NULL,
  workspace_id uuid NOT NULL,
  key text NOT NULL,
  type text NOT NULL,
  name_i18n jsonb NOT NULL,
  description_i18n jsonb,
  is_role_field boolean NOT NULL DEFAULT false,
  entity_type text NOT NULL DEFAULT 'issue',
  type_config jsonb NOT NULL DEFAULT '{}',
  is_filterable boolean NOT NULL DEFAULT true,
  filter_group text,
  is_indexed boolean NOT NULL DEFAULT false,
  schema_version int NOT NULL DEFAULT 1,
  index_suggested_at timestamptz,
  seed_key text,
  sort_key text COLLATE "C" NOT NULL,
  version int NOT NULL DEFAULT 1,
  archived_at timestamptz,
  created_by_type text NOT NULL DEFAULT 'user',
  created_by_id uuid,
  created_at timestamptz NOT NULL DEFAULT now(),
  updated_at timestamptz NOT NULL DEFAULT now(),
  PRIMARY KEY (id),
  UNIQUE (workspace_id, id),
  UNIQUE (workspace_id, key),
  FOREIGN KEY (workspace_id) REFERENCES workspaces (id) ON DELETE CASCADE,
  CHECK (key ~ '^[a-z][a-z0-9_]{1,39}$'),
  CHECK (type IN ('text', 'number', 'date', 'checkbox', 'url', 'select', 'multiselect', 'user', 'multiuser', 'issue_ref', 'project_ref', 'file')),
  CHECK (jsonb_typeof(name_i18n) = 'object'),
  CHECK (description_i18n IS NULL OR jsonb_typeof(description_i18n) = 'object'),
  CHECK (NOT is_role_field OR type IN ('user', 'multiuser')),
  CHECK (entity_type IN ('issue', 'project')),
  CHECK (entity_type = 'issue' OR (NOT is_role_field AND NOT is_indexed)),
  CHECK (created_by_type IN ('user', 'api_key', 'app', 'rule', 'loop', 'integration', 'sync', 'import', 'system', 'share_link')),
  CHECK (filter_group IS NULL OR char_length(filter_group) <= 40)
);
CREATE UNIQUE INDEX uq_custom_field_defs_seed_key ON custom_field_defs (workspace_id, seed_key) WHERE seed_key IS NOT NULL;
CREATE INDEX ix_custom_field_defs_catalogue ON custom_field_defs (workspace_id, sort_key) WHERE archived_at IS NULL;
CREATE INDEX ix_custom_field_defs_role_fields ON custom_field_defs (workspace_id) WHERE is_role_field AND archived_at IS NULL;

CREATE TABLE custom_field_options (
  id uuid NOT NULL,
  workspace_id uuid NOT NULL,
  field_id uuid NOT NULL,
  key text NOT NULL,
  label_i18n jsonb NOT NULL,
  color text,
  sort_key text COLLATE "C" NOT NULL,
  seed_key text,
  archived_at timestamptz,
  created_at timestamptz NOT NULL DEFAULT now(),
  PRIMARY KEY (id),
  UNIQUE (workspace_id, id),
  UNIQUE (field_id, key),
  FOREIGN KEY (workspace_id) REFERENCES workspaces (id) ON DELETE CASCADE,
  CONSTRAINT fk_custom_field_options_field_id FOREIGN KEY (workspace_id, field_id) REFERENCES custom_field_defs (workspace_id, id),
  CHECK (jsonb_typeof(label_i18n) = 'object'),
  CHECK (color IS NULL OR color ~ '^#[0-9A-Fa-f]{6}$')
);
CREATE INDEX ix_custom_field_options_pickers ON custom_field_options (field_id, sort_key) WHERE archived_at IS NULL;

CREATE TABLE field_configs (
  id uuid NOT NULL,
  workspace_id uuid NOT NULL,
  builtin_key text,
  custom_field_id uuid,
  team_id uuid,
  issue_type_id uuid,
  level smallint GENERATED ALWAYS AS ((CASE WHEN team_id IS NOT NULL THEN 1 ELSE 0 END) + (CASE WHEN issue_type_id IS NOT NULL THEN 2 ELSE 0 END)) STORED NOT NULL,
  is_visible boolean,
  required_mode text,
  required_status_ids uuid[],
  required_status_categories text[],
  customer_visible boolean,
  customer_editable text,
  edit_mode text,
  editable_by jsonb,
  label_i18n jsonb,
  help_i18n jsonb,
  default_kind text,
  default_value jsonb,
  group_key text,
  sort_key text COLLATE "C",
  placement jsonb,
  version int NOT NULL DEFAULT 1,
  seed_key text,
  created_at timestamptz NOT NULL DEFAULT now(),
  updated_at timestamptz NOT NULL DEFAULT now(),
  PRIMARY KEY (id),
  UNIQUE (workspace_id, id),
  CONSTRAINT uq_field_configs_layer UNIQUE NULLS NOT DISTINCT (workspace_id, builtin_key, custom_field_id, team_id, issue_type_id),
  FOREIGN KEY (workspace_id) REFERENCES workspaces (id) ON DELETE CASCADE,
  CONSTRAINT fk_field_configs_custom_field_id FOREIGN KEY (workspace_id, custom_field_id) REFERENCES custom_field_defs (workspace_id, id),
  CONSTRAINT fk_field_configs_team_id FOREIGN KEY (workspace_id, team_id) REFERENCES teams (workspace_id, id),
  CHECK ((builtin_key IS NULL) <> (custom_field_id IS NULL)),
  CHECK (required_mode IS NULL OR required_mode IN ('never', 'on_create', 'on_transition', 'always')),
  CHECK (required_mode IS DISTINCT FROM 'on_transition' OR coalesce(cardinality(required_status_ids), 0) > 0 OR coalesce(cardinality(required_status_categories), 0) > 0),
  CHECK (coalesce(required_mode = 'on_transition', false) OR (required_status_ids IS NULL AND required_status_categories IS NULL)),
  CHECK (required_status_categories IS NULL OR required_status_categories <@ ARRAY['triage', 'backlog', 'unstarted', 'started', 'completed', 'canceled']),
  CHECK (customer_editable IS NULL OR customer_editable IN ('never', 'until_triaged', 'always')),
  CHECK (edit_mode IS NULL OR edit_mode IN ('anyone', 'restricted')),
  CHECK (coalesce(edit_mode = 'restricted', false) = (editable_by IS NOT NULL)),
  CHECK (default_kind IS NULL OR default_kind IN ('none', 'static', 'current_user', 'team_default', 'role_default')),
  CHECK (default_kind IS DISTINCT FROM 'static' OR default_value IS NOT NULL),
  CHECK (group_key IS NULL OR group_key IN ('people', 'classification', 'planning', 'effort_dates', 'versions_env', 'custom', 'customer')),
  CHECK (label_i18n IS NULL OR jsonb_typeof(label_i18n) = 'object'),
  CHECK (help_i18n IS NULL OR jsonb_typeof(help_i18n) = 'object')
);
CREATE INDEX ix_field_configs_team ON field_configs (workspace_id, team_id) WHERE team_id IS NOT NULL;
CREATE INDEX ix_field_configs_issue_type ON field_configs (workspace_id, issue_type_id) WHERE issue_type_id IS NOT NULL;
CREATE INDEX ix_field_configs_level ON field_configs (workspace_id, level);
CREATE INDEX ix_field_configs_custom_field_id ON field_configs (workspace_id, custom_field_id) WHERE custom_field_id IS NOT NULL;

CREATE TABLE effective_field_configs (
  id uuid NOT NULL,
  workspace_id uuid NOT NULL,
  team_id uuid NOT NULL,
  issue_type_id uuid,
  fields jsonb NOT NULL,
  source_map jsonb NOT NULL,
  fields_epoch bigint NOT NULL,
  etag text NOT NULL,
  computed_at timestamptz NOT NULL DEFAULT now(),
  PRIMARY KEY (id),
  UNIQUE (workspace_id, id),
  CONSTRAINT uq_effective_field_configs_context UNIQUE NULLS NOT DISTINCT (workspace_id, team_id, issue_type_id),
  FOREIGN KEY (workspace_id) REFERENCES workspaces (id) ON DELETE CASCADE,
  CONSTRAINT fk_effective_field_configs_team_id FOREIGN KEY (workspace_id, team_id) REFERENCES teams (workspace_id, id)
);
CREATE INDEX ix_effective_field_configs_epoch ON effective_field_configs (workspace_id, fields_epoch);
CREATE INDEX ix_effective_field_configs_issue_type_id ON effective_field_configs (workspace_id, issue_type_id) WHERE issue_type_id IS NOT NULL;

CREATE FUNCTION config.trg_custom_field_limit() RETURNS trigger LANGUAGE plpgsql SET search_path = pg_catalog, public AS $f$
BEGIN
  IF NEW.archived_at IS NOT NULL THEN
    RETURN NEW;
  END IF;
  PERFORM pg_advisory_xact_lock(hashtextextended('config.custom_field_defs:' || NEW.workspace_id::text, 0));
  IF (SELECT count(*) FROM public.custom_field_defs d WHERE d.workspace_id = NEW.workspace_id AND d.archived_at IS NULL AND d.id <> NEW.id) >= 200 THEN
    RAISE EXCEPTION 'a workspace has at most 200 non-archived custom fields' USING ERRCODE = '23514';
  END IF;
  RETURN NEW;
END
$f$;
CREATE TRIGGER trg_custom_field_limit BEFORE INSERT OR UPDATE OF archived_at ON custom_field_defs FOR EACH ROW EXECUTE FUNCTION config.trg_custom_field_limit();

CREATE FUNCTION config.trg_option_field_type() RETURNS trigger LANGUAGE plpgsql SET search_path = pg_catalog, public AS $f$
BEGIN
  IF EXISTS (SELECT 1 FROM public.custom_field_defs d WHERE d.workspace_id = NEW.workspace_id AND d.id = NEW.field_id AND d.type NOT IN ('select', 'multiselect')) THEN
    RAISE EXCEPTION 'options belong to a field of type select or multiselect' USING ERRCODE = '23514';
  END IF;
  RETURN NEW;
END
$f$;
CREATE TRIGGER trg_option_field_type BEFORE INSERT OR UPDATE OF field_id ON custom_field_options FOR EACH ROW EXECUTE FUNCTION config.trg_option_field_type();

CREATE TRIGGER touch_updated_at BEFORE UPDATE ON custom_field_defs FOR EACH ROW EXECUTE FUNCTION set_updated_at();
CREATE TRIGGER touch_updated_at BEFORE UPDATE ON field_configs FOR EACH ROW EXECUTE FUNCTION set_updated_at();

REVOKE ALL ON custom_field_defs, custom_field_options, field_configs, effective_field_configs FROM PUBLIC;
REVOKE ALL ON FUNCTION config.trg_custom_field_limit(), config.trg_option_field_type() FROM PUBLIC;
GRANT SELECT ON custom_field_defs TO draqen_app;
GRANT INSERT ON custom_field_defs TO draqen_app;
GRANT UPDATE (type, name_i18n, description_i18n, type_config, is_filterable, filter_group, is_indexed, schema_version, index_suggested_at, sort_key, version, archived_at, updated_at) ON custom_field_defs TO draqen_app;
GRANT SELECT ON custom_field_options TO draqen_app;
GRANT INSERT ON custom_field_options TO draqen_app;
GRANT UPDATE (label_i18n, color, sort_key, archived_at) ON custom_field_options TO draqen_app;
GRANT SELECT ON field_configs TO draqen_app;
GRANT INSERT ON field_configs TO draqen_app;
GRANT UPDATE (is_visible, required_mode, required_status_ids, required_status_categories, customer_visible, customer_editable, edit_mode, editable_by, label_i18n, help_i18n, default_kind, default_value, group_key, sort_key, placement, version, updated_at) ON field_configs TO draqen_app;
GRANT DELETE ON field_configs TO draqen_app;
GRANT SELECT ON effective_field_configs TO draqen_app;
GRANT INSERT ON effective_field_configs TO draqen_app;
GRANT UPDATE (fields, source_map, fields_epoch, etag, computed_at) ON effective_field_configs TO draqen_app;
GRANT DELETE ON effective_field_configs TO draqen_app;
