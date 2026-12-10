-- +module: config
-- +phase: expand
-- Owner: F03 (F03-37, data-model 03 section 12 step 11). blueprint_trusted_keys (3.22), blueprints (3.20), blueprint_versions (3.21) and workspace_blueprint_applications (3.23).
-- NOT in this unit (steps 15 and 16, F03-37 row): the built-in blueprints and the product signing key. No key is seeded because no product key pair exists yet (OPEN item).
-- blueprints and blueprint_versions have nullable workspace_id: NULL is an instance row (built-in or bootstrapped). Their foreign keys are the composite tenant keys of the DB fix
-- pass (docs ddl 03), which the tenant lint requires; a composite key is not checked while workspace_id is NULL.
-- DECISION NEEDED (OPEN item of the PR): workspace_blueprint_applications.blueprint_id and blueprint_version_id are NOT given foreign keys. The fix pass makes them composite
-- (workspace_id, blueprint_id) -> blueprints (workspace_id, id), but an application row always has a workspace and the blueprint it applies is usually an instance row
-- (workspace_id NULL: software-team, support, blank), which such a key can never match. A plain key on id is refused by the tenant lint. The columns and their indexes exist; an
-- owner decision (plain key with a lint exception, a trigger, or a copy of the built-in into the workspace) is needed before a key is added.
-- blueprint_versions is immutable (3.21: no updated_at, no UPDATE grant); the DB fix pass adds an updated_at column to it, which contradicts that block and is not followed
-- (the same decision as config_versions in 20260101000710). The content is at most 2,000,000 characters as text.
-- Grants (draqen_app only): trusted keys are read; blueprints are read, created, edited and deleted (custom ones, with their versions); versions are read, appended and deleted with
-- their blueprint; applications are read, created and progressed (kept for ever, no DELETE). Instance rows are invisible to the app role (see the policy file).
-- +goose Up
CREATE TABLE blueprint_trusted_keys (
  key_id text NOT NULL,
  label text NOT NULL,
  public_key text NOT NULL,
  is_builtin boolean NOT NULL DEFAULT false,
  revoked_at timestamptz,
  created_at timestamptz NOT NULL DEFAULT now(),
  PRIMARY KEY (key_id)
);

CREATE TABLE blueprints (
  id uuid NOT NULL,
  workspace_id uuid,
  key text NOT NULL,
  name_i18n jsonb NOT NULL,
  description_i18n jsonb,
  source text NOT NULL,
  source_url text,
  is_builtin boolean NOT NULL DEFAULT false,
  latest_version int NOT NULL DEFAULT 1,
  archived_at timestamptz,
  created_at timestamptz NOT NULL DEFAULT now(),
  PRIMARY KEY (id),
  UNIQUE (workspace_id, id),
  CONSTRAINT uq_blueprints_key UNIQUE NULLS NOT DISTINCT (workspace_id, key),
  FOREIGN KEY (workspace_id) REFERENCES workspaces (id) ON DELETE CASCADE,
  CHECK (source IN ('builtin', 'custom', 'imported', 'registry')),
  CHECK (is_builtin = (source = 'builtin')),
  CHECK (jsonb_typeof(name_i18n) = 'object'),
  CHECK (description_i18n IS NULL OR jsonb_typeof(description_i18n) = 'object')
);

CREATE TABLE blueprint_versions (
  id uuid NOT NULL,
  workspace_id uuid,
  blueprint_id uuid NOT NULL,
  version int NOT NULL,
  format_version int NOT NULL,
  content jsonb NOT NULL,
  parts text[] NOT NULL,
  min_app_version text,
  checksum text NOT NULL,
  signature text,
  signing_key_id text,
  changelog text,
  created_by_id uuid,
  created_at timestamptz NOT NULL DEFAULT now(),
  PRIMARY KEY (id),
  UNIQUE (workspace_id, id),
  UNIQUE (blueprint_id, version),
  FOREIGN KEY (workspace_id) REFERENCES workspaces (id) ON DELETE CASCADE,
  CONSTRAINT fk_blueprint_versions_blueprint_id FOREIGN KEY (workspace_id, blueprint_id) REFERENCES blueprints (workspace_id, id),
  CONSTRAINT fk_blueprint_versions_signing_key_id FOREIGN KEY (signing_key_id) REFERENCES blueprint_trusted_keys (key_id),
  CHECK (octet_length(content::text) <= 2000000)
);
CREATE INDEX ix_blueprint_versions_signing_key_id ON blueprint_versions (workspace_id, signing_key_id) WHERE signing_key_id IS NOT NULL;

CREATE TABLE workspace_blueprint_applications (
  id uuid NOT NULL,
  workspace_id uuid NOT NULL,
  blueprint_id uuid NOT NULL,
  blueprint_version_id uuid NOT NULL,
  mode text NOT NULL,
  status text NOT NULL DEFAULT 'applied',
  selections jsonb NOT NULL DEFAULT '{}',
  merge_report jsonb NOT NULL,
  draft_id uuid,
  config_version_ids uuid[] NOT NULL DEFAULT '{}',
  applied_by_id uuid,
  applied_at timestamptz NOT NULL DEFAULT now(),
  created_at timestamptz NOT NULL DEFAULT now(),
  PRIMARY KEY (id),
  UNIQUE (workspace_id, id),
  FOREIGN KEY (workspace_id) REFERENCES workspaces (id) ON DELETE CASCADE,
  CONSTRAINT fk_workspace_blueprint_applications_draft_id FOREIGN KEY (workspace_id, draft_id) REFERENCES config_drafts (workspace_id, id),
  CHECK (mode IN ('creation', 'additive')),
  CHECK (status IN ('previewed', 'applied', 'failed', 'reverted'))
);
CREATE INDEX ix_workspace_blueprint_applications_history ON workspace_blueprint_applications (workspace_id, applied_at DESC);
CREATE INDEX ix_workspace_blueprint_applications_blueprint ON workspace_blueprint_applications (workspace_id, blueprint_id, applied_at DESC);
CREATE INDEX ix_workspace_blueprint_applications_blueprint_version_id ON workspace_blueprint_applications (workspace_id, blueprint_version_id);
CREATE INDEX ix_workspace_blueprint_applications_draft_id ON workspace_blueprint_applications (workspace_id, draft_id) WHERE draft_id IS NOT NULL;

REVOKE ALL ON blueprint_trusted_keys, blueprints, blueprint_versions, workspace_blueprint_applications FROM PUBLIC;
GRANT SELECT ON blueprint_trusted_keys TO draqen_app;
GRANT SELECT ON blueprints TO draqen_app;
GRANT INSERT ON blueprints TO draqen_app;
GRANT UPDATE (name_i18n, description_i18n, source_url, latest_version, archived_at) ON blueprints TO draqen_app;
GRANT DELETE ON blueprints TO draqen_app;
GRANT SELECT ON blueprint_versions TO draqen_app;
GRANT INSERT ON blueprint_versions TO draqen_app;
GRANT DELETE ON blueprint_versions TO draqen_app;
GRANT SELECT ON workspace_blueprint_applications TO draqen_app;
GRANT INSERT ON workspace_blueprint_applications TO draqen_app;
GRANT UPDATE (status, selections, merge_report, draft_id, config_version_ids, applied_by_id, applied_at) ON workspace_blueprint_applications TO draqen_app;
