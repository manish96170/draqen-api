-- +module: releases
-- +phase: expand
-- Owner: F11 module, written by F10 (F10-92, data-model 04 section 19 step 6 and 11a). release_pipelines (7.4), versions (7.1) with pipeline_id and restricted_count, issue_versions (7.2)
-- and releases (7.3) with publish_seq. release_pipelines is created first because versions.pipeline_id references it.
-- versions.import_job_id has no foreign key (import_jobs is a platform table of F00-U106, not merged). Guests and customers: restrictive policies (14.1) let them read only versions
-- of a customer_visible project, or versions that have a release for customers or by link, and releases with audience customers or link.
-- Grants (draqen_app only): SELECT, INSERT, UPDATE and DELETE on every table of the module. RLS: ENABLE, FORCE and ws_isolation on all four tables.
-- +goose Up
CREATE TABLE release_pipelines (
  id uuid NOT NULL,
  workspace_id uuid NOT NULL,
  created_at timestamptz NOT NULL DEFAULT now(),
  updated_at timestamptz NOT NULL DEFAULT now(),
  archived_at timestamptz,
  deleted_at timestamptz,
  version int NOT NULL DEFAULT 1,
  created_by_type text NOT NULL DEFAULT 'user' CHECK (created_by_type IN ('user', 'app', 'system', 'rule')),
  created_by_id uuid,
  name text NOT NULL,
  kind text NOT NULL CHECK (kind IN ('continuous', 'scheduled')),
  scope_type text NOT NULL CHECK (scope_type IN ('workspace', 'team', 'project')),
  team_id uuid,
  project_id uuid,
  stages jsonb NOT NULL DEFAULT '[]',
  is_active boolean NOT NULL DEFAULT true,
  sort_key text COLLATE "C" NOT NULL,
  PRIMARY KEY (id),
  UNIQUE (workspace_id, id),
  FOREIGN KEY (workspace_id) REFERENCES workspaces (id) ON DELETE CASCADE,
  CHECK ((scope_type = 'workspace' AND team_id IS NULL AND project_id IS NULL) OR (scope_type = 'team' AND team_id IS NOT NULL AND project_id IS NULL) OR (scope_type = 'project' AND project_id IS NOT NULL AND team_id IS NULL)),
  CONSTRAINT fk_release_pipelines_team_id FOREIGN KEY (workspace_id, team_id) REFERENCES teams (workspace_id, id),
  CONSTRAINT fk_release_pipelines_project_id FOREIGN KEY (workspace_id, project_id) REFERENCES projects (workspace_id, id)
);

CREATE TRIGGER touch_updated_at BEFORE UPDATE ON release_pipelines FOR EACH ROW EXECUTE FUNCTION set_updated_at();

CREATE UNIQUE INDEX ux_release_pipelines_name ON release_pipelines (workspace_id, lower(name)) WHERE deleted_at IS NULL;
CREATE INDEX ix_release_pipelines_kind ON release_pipelines (workspace_id, kind, sort_key, id) WHERE deleted_at IS NULL;
CREATE INDEX ix_release_pipelines_team_id ON release_pipelines (workspace_id, team_id) WHERE team_id IS NOT NULL;
CREATE INDEX ix_release_pipelines_project_id ON release_pipelines (workspace_id, project_id) WHERE project_id IS NOT NULL;

CREATE TABLE versions (
  id uuid NOT NULL,
  workspace_id uuid NOT NULL,
  created_at timestamptz NOT NULL DEFAULT now(),
  updated_at timestamptz NOT NULL DEFAULT now(),
  archived_at timestamptz,
  deleted_at timestamptz,
  version int NOT NULL DEFAULT 1,
  created_by_type text NOT NULL DEFAULT 'user' CHECK (created_by_type IN ('user', 'app', 'system', 'rule')),
  created_by_id uuid,
  origin text NOT NULL DEFAULT 'native' CHECK (origin IN ('native', 'imported', 'synced')),
  origin_source text,
  import_job_id uuid,
  scope_type text NOT NULL CHECK (scope_type IN ('workspace', 'team', 'project')),
  team_id uuid,
  project_id uuid,
  name text NOT NULL,
  description_text text,
  state text NOT NULL DEFAULT 'planned' CHECK (state IN ('planned', 'in_progress', 'released', 'archived')),
  start_date date,
  release_date date,
  released_at timestamptz,
  sort_key text COLLATE "C" NOT NULL,
  issue_count int NOT NULL DEFAULT 0,
  fixed_count int NOT NULL DEFAULT 0,
  done_count int NOT NULL DEFAULT 0,
  unresolved_count int NOT NULL DEFAULT 0,
  restricted_count int NOT NULL DEFAULT 0,
  pipeline_id uuid,
  PRIMARY KEY (id),
  UNIQUE (workspace_id, id),
  FOREIGN KEY (workspace_id) REFERENCES workspaces (id) ON DELETE CASCADE,
  CHECK ((scope_type = 'workspace' AND team_id IS NULL AND project_id IS NULL) OR (scope_type = 'team' AND team_id IS NOT NULL AND project_id IS NULL) OR (scope_type = 'project' AND project_id IS NOT NULL AND team_id IS NULL)),
  CONSTRAINT fk_versions_team_id FOREIGN KEY (workspace_id, team_id) REFERENCES teams (workspace_id, id),
  CONSTRAINT fk_versions_project_id FOREIGN KEY (workspace_id, project_id) REFERENCES projects (workspace_id, id),
  CONSTRAINT fk_versions_pipeline_id FOREIGN KEY (workspace_id, pipeline_id) REFERENCES release_pipelines (workspace_id, id)
);

CREATE TRIGGER touch_updated_at BEFORE UPDATE ON versions FOR EACH ROW EXECUTE FUNCTION set_updated_at();

CREATE UNIQUE INDEX ux_versions_name ON versions (workspace_id, scope_type, coalesce(team_id, project_id, '00000000-0000-0000-0000-000000000000'::uuid), lower(name)) WHERE deleted_at IS NULL;
CREATE INDEX ix_versions_team ON versions (workspace_id, team_id, state, sort_key, id) WHERE deleted_at IS NULL AND archived_at IS NULL;
CREATE INDEX ix_versions_project ON versions (workspace_id, project_id, state, sort_key, id);
CREATE INDEX ix_versions_upcoming ON versions (workspace_id, release_date) WHERE state IN ('planned', 'in_progress');
CREATE INDEX ix_versions_import_job_id ON versions (workspace_id, import_job_id) WHERE import_job_id IS NOT NULL;
CREATE INDEX ix_versions_pipeline_id ON versions (workspace_id, pipeline_id) WHERE pipeline_id IS NOT NULL;

CREATE TABLE issue_versions (
  id uuid NOT NULL DEFAULT gen_random_uuid(),
  workspace_id uuid NOT NULL,
  issue_id uuid NOT NULL,
  version_id uuid NOT NULL,
  kind text NOT NULL CHECK (kind IN ('affects', 'fix')),
  added_at timestamptz NOT NULL DEFAULT now(),
  added_by_id uuid,
  UNIQUE (workspace_id, id),
  FOREIGN KEY (workspace_id) REFERENCES workspaces (id) ON DELETE CASCADE,
  PRIMARY KEY (issue_id, version_id, kind),
  CONSTRAINT fk_issue_versions_issue_id FOREIGN KEY (workspace_id, issue_id) REFERENCES issues (workspace_id, id) ON DELETE CASCADE,
  CONSTRAINT fk_issue_versions_version_id FOREIGN KEY (workspace_id, version_id) REFERENCES versions (workspace_id, id) ON DELETE CASCADE,
  CONSTRAINT fk_issue_versions_added_by_id FOREIGN KEY (workspace_id, added_by_id) REFERENCES workspace_members (workspace_id, user_id)
);

CREATE INDEX ix_issue_versions_scope ON issue_versions (workspace_id, version_id, kind, issue_id);
CREATE INDEX ix_issue_versions_issue ON issue_versions (workspace_id, issue_id);
CREATE INDEX ix_issue_versions_added_by_id ON issue_versions (workspace_id, added_by_id) WHERE added_by_id IS NOT NULL;

CREATE TABLE releases (
  id uuid NOT NULL,
  workspace_id uuid NOT NULL,
  created_at timestamptz NOT NULL DEFAULT now(),
  updated_at timestamptz NOT NULL DEFAULT now(),
  created_by_type text NOT NULL DEFAULT 'user' CHECK (created_by_type IN ('user', 'app', 'system', 'rule')),
  created_by_id uuid,
  version_id uuid NOT NULL UNIQUE,
  status text NOT NULL DEFAULT 'draft' CHECK (status IN ('draft', 'published', 'unpublished')),
  title text NOT NULL,
  notes_json jsonb,
  notes_text text,
  generator_config jsonb NOT NULL DEFAULT '{}',
  audience text NOT NULL DEFAULT 'internal' CHECK (audience IN ('internal', 'customers', 'link')),
  slug text NOT NULL,
  published_at timestamptz,
  published_by_id uuid,
  publish_seq int NOT NULL DEFAULT 0,
  announce jsonb NOT NULL DEFAULT '{}',
  announced_at timestamptz,
  version int NOT NULL DEFAULT 1,
  search tsvector GENERATED ALWAYS AS (to_tsvector('simple', coalesce(title, '') || ' ' || coalesce(notes_text, ''))) STORED,
  PRIMARY KEY (id),
  UNIQUE (workspace_id, id),
  FOREIGN KEY (workspace_id) REFERENCES workspaces (id) ON DELETE CASCADE,
  UNIQUE (workspace_id, slug),
  CONSTRAINT fk_releases_version_id FOREIGN KEY (workspace_id, version_id) REFERENCES versions (workspace_id, id),
  CONSTRAINT fk_releases_published_by_id FOREIGN KEY (workspace_id, published_by_id) REFERENCES workspace_members (workspace_id, user_id)
);

CREATE TRIGGER touch_updated_at BEFORE UPDATE ON releases FOR EACH ROW EXECUTE FUNCTION set_updated_at();

CREATE INDEX ix_releases_search ON releases USING gin (search);
CREATE INDEX ix_releases_published ON releases (workspace_id, audience, published_at DESC, id DESC) WHERE status = 'published';
CREATE INDEX ix_releases_published_by_id ON releases (workspace_id, published_by_id) WHERE published_by_id IS NOT NULL;

ALTER TABLE release_pipelines ENABLE ROW LEVEL SECURITY;
ALTER TABLE release_pipelines FORCE ROW LEVEL SECURITY;
CREATE POLICY ws_isolation ON release_pipelines USING (workspace_id = nullif(current_setting('app.workspace_id', true), '')::uuid) WITH CHECK (workspace_id = nullif(current_setting('app.workspace_id', true), '')::uuid);

ALTER TABLE versions ENABLE ROW LEVEL SECURITY;
ALTER TABLE versions FORCE ROW LEVEL SECURITY;
CREATE POLICY ws_isolation ON versions USING (workspace_id = nullif(current_setting('app.workspace_id', true), '')::uuid) WITH CHECK (workspace_id = nullif(current_setting('app.workspace_id', true), '')::uuid);

ALTER TABLE issue_versions ENABLE ROW LEVEL SECURITY;
ALTER TABLE issue_versions FORCE ROW LEVEL SECURITY;
CREATE POLICY ws_isolation ON issue_versions USING (workspace_id = nullif(current_setting('app.workspace_id', true), '')::uuid) WITH CHECK (workspace_id = nullif(current_setting('app.workspace_id', true), '')::uuid);

ALTER TABLE releases ENABLE ROW LEVEL SECURITY;
ALTER TABLE releases FORCE ROW LEVEL SECURITY;
CREATE POLICY ws_isolation ON releases USING (workspace_id = nullif(current_setting('app.workspace_id', true), '')::uuid) WITH CHECK (workspace_id = nullif(current_setting('app.workspace_id', true), '')::uuid);

CREATE POLICY member_type_guard ON releases AS RESTRICTIVE TO draqen_app USING (coalesce(nullif(current_setting('app.member_type', true), ''), 'customer') = 'internal' OR audience IN ('customers', 'link'));
CREATE POLICY member_type_guard ON versions AS RESTRICTIVE TO draqen_app USING (coalesce(nullif(current_setting('app.member_type', true), ''), 'customer') = 'internal'
  OR (scope_type = 'project' AND EXISTS (SELECT 1 FROM projects p WHERE p.workspace_id = versions.workspace_id AND p.id = versions.project_id AND p.visibility = 'customer_visible'))
  OR EXISTS (SELECT 1 FROM releases r WHERE r.workspace_id = versions.workspace_id AND r.version_id = versions.id AND r.audience IN ('customers', 'link')));

REVOKE ALL ON release_pipelines, versions, issue_versions, releases FROM PUBLIC;

GRANT SELECT, INSERT, UPDATE, DELETE ON release_pipelines, versions, issue_versions, releases TO draqen_app;
