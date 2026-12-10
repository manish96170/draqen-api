-- +module: issues
-- +phase: expand
-- Owner: F04 (F04-U50, data-model 02 section 11 step 001). The first file of module issues: the schema issues (trigger and seed functions of the module) and issue_types (3.2),
-- issue_type_rules (3.3) and resolutions (3.5). team_issue_types (3.4) belongs to module config (F03-37); the foreign keys from config tables to issue_types are added by the
-- cross-domain file of this module (NOT VALID, then VALIDATE).
-- Surrogate keys: issue_type_rules has the natural key (parent_type_id, child_type_id) and no id, so it gets id with a gen_random_uuid() default, never read, only for the
-- UNIQUE (workspace_id, id) that migrationlint requires on every tenant table (the convention of the identity and config modules). created_at of the three tables is the
-- standard column the DB fix pass adds (00-conventions section 2).
-- key is immutable: issues.trg_immutable (trigger and no UPDATE grant on the column). The name checks of the data model (the workspace default language is a key of name) need the
-- workspace language and stay in the service.
-- Grants (draqen_app only; nothing for PUBLIC): types and resolutions are read, created and edited, never deleted (a type or resolution that issues reference is archived, 3.2, 3.5);
-- rules are read, created and deleted (the hierarchy is replaced by editing the rows). key, is_system and kind are never updated.
-- +goose Up
CREATE SCHEMA IF NOT EXISTS issues;

CREATE FUNCTION issues.trg_immutable() RETURNS trigger LANGUAGE plpgsql SET search_path = pg_catalog, public AS $f$
DECLARE
  v_col text;
BEGIN
  FOREACH v_col IN ARRAY TG_ARGV LOOP
    IF to_jsonb(NEW) -> v_col IS DISTINCT FROM to_jsonb(OLD) -> v_col THEN
      RAISE EXCEPTION '%.% is immutable', TG_TABLE_NAME, v_col USING ERRCODE = '23514';
    END IF;
  END LOOP;
  RETURN NEW;
END
$f$;

CREATE TABLE issue_types (
  id uuid NOT NULL,
  workspace_id uuid NOT NULL,
  key text NOT NULL,
  name jsonb NOT NULL,
  plural_name jsonb NOT NULL,
  description text,
  icon text NOT NULL DEFAULT 'circle',
  color text NOT NULL DEFAULT '#6b7280',
  level smallint NOT NULL DEFAULT 1,
  allow_top_level boolean NOT NULL DEFAULT true,
  default_customer_visible boolean NOT NULL DEFAULT false,
  is_system boolean NOT NULL DEFAULT false,
  position int NOT NULL DEFAULT 0,
  archived_at timestamptz,
  version int NOT NULL DEFAULT 1,
  created_at timestamptz NOT NULL DEFAULT now(),
  updated_at timestamptz NOT NULL DEFAULT now(),
  PRIMARY KEY (id),
  UNIQUE (workspace_id, id),
  UNIQUE (workspace_id, key),
  FOREIGN KEY (workspace_id) REFERENCES workspaces (id) ON DELETE CASCADE,
  CHECK (key ~ '^[a-z][a-z0-9_]{1,31}$'),
  CHECK (jsonb_typeof(name) = 'object'),
  CHECK (jsonb_typeof(plural_name) = 'object'),
  CHECK (color ~ '^#[0-9a-fA-F]{6}$'),
  CHECK (level BETWEEN 0 AND 9),
  CHECK (version >= 1)
);
CREATE INDEX ix_issue_types_picker ON issue_types (workspace_id, position) WHERE archived_at IS NULL;
CREATE TRIGGER trg_issue_types_immutable BEFORE UPDATE ON issue_types FOR EACH ROW EXECUTE FUNCTION issues.trg_immutable('key', 'is_system');
CREATE TRIGGER touch_updated_at BEFORE UPDATE ON issue_types FOR EACH ROW EXECUTE FUNCTION set_updated_at();

CREATE TABLE issue_type_rules (
  workspace_id uuid NOT NULL,
  parent_type_id uuid NOT NULL,
  child_type_id uuid NOT NULL,
  created_at timestamptz NOT NULL DEFAULT now(),
  id uuid NOT NULL DEFAULT gen_random_uuid(),
  PRIMARY KEY (parent_type_id, child_type_id),
  UNIQUE (workspace_id, id),
  FOREIGN KEY (workspace_id) REFERENCES workspaces (id) ON DELETE CASCADE,
  CONSTRAINT fk_issue_type_rules_parent_type_id FOREIGN KEY (workspace_id, parent_type_id) REFERENCES issue_types (workspace_id, id),
  CONSTRAINT fk_issue_type_rules_child_type_id FOREIGN KEY (workspace_id, child_type_id) REFERENCES issue_types (workspace_id, id)
);
CREATE INDEX ix_issue_type_rules_child ON issue_type_rules (workspace_id, child_type_id);

CREATE TABLE resolutions (
  id uuid NOT NULL,
  workspace_id uuid NOT NULL,
  kind text NOT NULL DEFAULT 'resolution',
  key text NOT NULL,
  name jsonb NOT NULL,
  system_key text,
  position int NOT NULL DEFAULT 0,
  archived_at timestamptz,
  created_at timestamptz NOT NULL DEFAULT now(),
  PRIMARY KEY (id),
  UNIQUE (workspace_id, id),
  UNIQUE (workspace_id, kind, key),
  FOREIGN KEY (workspace_id) REFERENCES workspaces (id) ON DELETE CASCADE,
  CHECK (kind IN ('resolution', 'decline_reason')),
  CHECK (jsonb_typeof(name) = 'object')
);
CREATE INDEX ix_resolutions_picker ON resolutions (workspace_id, kind, position) WHERE archived_at IS NULL;
CREATE TRIGGER trg_resolutions_immutable BEFORE UPDATE ON resolutions FOR EACH ROW EXECUTE FUNCTION issues.trg_immutable('kind', 'key', 'system_key');

REVOKE ALL ON FUNCTION issues.trg_immutable() FROM PUBLIC;
REVOKE ALL ON issue_types, issue_type_rules, resolutions FROM PUBLIC;
GRANT USAGE ON SCHEMA issues TO draqen_app, draqen_worker;
GRANT SELECT, INSERT ON issue_types, resolutions TO draqen_app;
GRANT UPDATE (name, plural_name, description, icon, color, level, allow_top_level, default_customer_visible, position, archived_at, version, updated_at) ON issue_types TO draqen_app;
GRANT UPDATE (name, position, archived_at) ON resolutions TO draqen_app;
GRANT SELECT, INSERT, DELETE ON issue_type_rules TO draqen_app;
