-- +module: platform
-- +phase: expand
-- Owner: F00 (U105). The three tables of the configuration engine as data-model 03 3.31 to 3.33 define them (U21 persists to them): config_epochs
-- (monotonic counters per workspace), config_drafts (one editable working copy per subject) and config_versions (immutable published snapshots).
-- config_drafts has an updated_at column (trigger) although the 3.32 column table omits it: its own index (workspace_id, status, updated_at desc) names it.
-- config_epochs gets an id column (never read, never updated) although 3.31 says none: migrationlint requires UNIQUE (workspace_id, id) on every tenant
-- table, as workspace_sync and authz_epochs do; the primary key stays (workspace_id).
-- Additive: nothing existing is altered. All three are tenant tables: ENABLE and FORCE RLS with the ws_isolation policy and UNIQUE (workspace_id, id)
-- where there is an id. The workspaces table does not exist yet, so the FK config_epochs.workspace_id -> workspaces(id) ON DELETE CASCADE is added by
-- the identity base unit (F02-48, rule of db/migrations-order.md). No row is created here: config.Init(ws) creates the epoch row with the workspace.
-- config_drafts.published_version_id is the composite FK (workspace_id, published_version_id) -> config_versions (workspace_id, id), so a draft cannot
-- point at a version of another workspace (MATCH SIMPLE: the pair is not checked while published_version_id is NULL).
-- Grants (draqen_app only, nothing for PUBLIC or any other role): epochs are read, created and bumped; drafts are read, created and updated (the
-- identity columns are never updated; the 30 day purge of published and discarded drafts is a later unit and gets its own DELETE); versions are
-- read and appended, never updated or deleted by a runtime role (immutable; the retention prune is a later unit).
-- +goose Up

CREATE TABLE config_epochs (
  workspace_id uuid NOT NULL,
  id uuid NOT NULL DEFAULT gen_random_uuid(),
  fields_epoch bigint NOT NULL DEFAULT 1,
  workflow_epoch bigint NOT NULL DEFAULT 1,
  terminology_epoch bigint NOT NULL DEFAULT 1,
  settings_epoch bigint NOT NULL DEFAULT 1,
  branding_epoch bigint NOT NULL DEFAULT 1,
  regional_epoch bigint NOT NULL DEFAULT 1,
  roles_epoch bigint NOT NULL DEFAULT 1,
  rules_epoch bigint NOT NULL DEFAULT 1,
  updated_at timestamptz NOT NULL DEFAULT now(),
  PRIMARY KEY (workspace_id),
  UNIQUE (workspace_id, id),
  CHECK (fields_epoch >= 1 AND workflow_epoch >= 1 AND terminology_epoch >= 1 AND settings_epoch >= 1
    AND branding_epoch >= 1 AND regional_epoch >= 1 AND roles_epoch >= 1 AND rules_epoch >= 1)
);

CREATE TABLE config_versions (
  id uuid NOT NULL DEFAULT gen_random_uuid(),
  workspace_id uuid NOT NULL,
  domain text NOT NULL CHECK (domain IN ('workflow', 'fields', 'roles', 'rules')),
  subject_id uuid,
  version int NOT NULL CHECK (version >= 1),
  snapshot jsonb NOT NULL,
  diff jsonb,
  source text NOT NULL DEFAULT 'publish' CHECK (source IN ('publish', 'restore', 'blueprint', 'import', 'system', 'autopublish')),
  restored_from_version int CHECK (restored_from_version >= 1),
  comment text,
  checksum text NOT NULL,
  published_by_type text,
  published_by_id uuid,
  published_at timestamptz NOT NULL DEFAULT now(),
  PRIMARY KEY (id),
  UNIQUE (workspace_id, id),
  UNIQUE NULLS NOT DISTINCT (workspace_id, domain, subject_id, version)
);

CREATE TABLE config_drafts (
  id uuid NOT NULL DEFAULT gen_random_uuid(),
  workspace_id uuid NOT NULL,
  domain text NOT NULL CHECK (domain IN ('workflow', 'fields', 'roles', 'rules', 'blueprint')),
  subject_id uuid,
  title text,
  document jsonb NOT NULL CHECK (octet_length(document::text) <= 5000000),
  base_version int NOT NULL DEFAULT 0 CHECK (base_version >= 0),
  status text NOT NULL DEFAULT 'open' CHECK (status IN ('open', 'publishing', 'published', 'discarded', 'conflicted')),
  validation jsonb,
  validated_at timestamptz,
  published_version_id uuid,
  version int NOT NULL DEFAULT 1 CHECK (version >= 1),
  created_by_id uuid NOT NULL,
  updated_by_id uuid NOT NULL,
  published_at timestamptz,
  discarded_at timestamptz,
  updated_at timestamptz NOT NULL DEFAULT now(),
  PRIMARY KEY (id),
  UNIQUE (workspace_id, id),
  FOREIGN KEY (workspace_id, published_version_id) REFERENCES config_versions (workspace_id, id)
);
CREATE UNIQUE INDEX ux_config_drafts_open ON config_drafts (workspace_id, domain, subject_id) NULLS NOT DISTINCT WHERE status IN ('open', 'publishing', 'conflicted');
CREATE INDEX ix_config_drafts_status ON config_drafts (workspace_id, status, updated_at DESC);
CREATE INDEX ix_config_drafts_base ON config_drafts (workspace_id, base_version);

ALTER TABLE config_epochs ENABLE ROW LEVEL SECURITY;
ALTER TABLE config_epochs FORCE ROW LEVEL SECURITY;
CREATE POLICY ws_isolation ON config_epochs USING (workspace_id = nullif(current_setting('app.workspace_id', true), '')::uuid) WITH CHECK (workspace_id = nullif(current_setting('app.workspace_id', true), '')::uuid);
ALTER TABLE config_drafts ENABLE ROW LEVEL SECURITY;
ALTER TABLE config_drafts FORCE ROW LEVEL SECURITY;
CREATE POLICY ws_isolation ON config_drafts USING (workspace_id = nullif(current_setting('app.workspace_id', true), '')::uuid) WITH CHECK (workspace_id = nullif(current_setting('app.workspace_id', true), '')::uuid);
ALTER TABLE config_versions ENABLE ROW LEVEL SECURITY;
ALTER TABLE config_versions FORCE ROW LEVEL SECURITY;
CREATE POLICY ws_isolation ON config_versions USING (workspace_id = nullif(current_setting('app.workspace_id', true), '')::uuid) WITH CHECK (workspace_id = nullif(current_setting('app.workspace_id', true), '')::uuid);

CREATE FUNCTION config_touch_updated_at() RETURNS trigger LANGUAGE plpgsql SET search_path = pg_catalog AS $f$
BEGIN
  NEW.updated_at := now();
  RETURN NEW;
END
$f$;
CREATE TRIGGER touch_updated_at BEFORE UPDATE ON config_epochs FOR EACH ROW EXECUTE FUNCTION config_touch_updated_at();
CREATE TRIGGER touch_updated_at BEFORE UPDATE ON config_drafts FOR EACH ROW EXECUTE FUNCTION config_touch_updated_at();

REVOKE ALL ON config_epochs, config_drafts, config_versions FROM PUBLIC;
REVOKE ALL ON FUNCTION config_touch_updated_at() FROM PUBLIC;

GRANT SELECT, INSERT ON config_epochs TO draqen_app;
GRANT UPDATE (fields_epoch, workflow_epoch, terminology_epoch, settings_epoch, branding_epoch, regional_epoch, roles_epoch, rules_epoch, updated_at) ON config_epochs TO draqen_app;
GRANT SELECT, INSERT ON config_drafts TO draqen_app;
GRANT UPDATE (title, document, base_version, status, validation, validated_at, published_version_id, version, updated_by_id, published_at, discarded_at, updated_at) ON config_drafts TO draqen_app;
GRANT SELECT, INSERT ON config_versions TO draqen_app;
