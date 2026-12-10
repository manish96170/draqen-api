-- +module: planning
-- +phase: expand
-- Owner: F10 (F10-92, data-model 04 section 19 steps 3 and 11a, and the base tables of the initiative parity units that the row names: initiatives and initiative_updates).
-- milestones (5.11), project_updates (5.5), project_dependencies (5.6) with the acyclic guard, project_resources (5.7), project_templates (5.8), project_snapshots (5.10), initiatives
-- (5.13) and initiative_updates (5.14), then the deferred constraints of step 3: projects.template_id, projects.latest_update_id, initiatives.latest_update_id.
-- project_dependencies guard: the constraint trigger project_dependencies_acyclic refuses a commit that closes a cycle among the dependency edges of a workspace (the service takes the
-- advisory lock; this is the backstop).
-- project_snapshots carries the security-level dimension of step 13a from the start (security_level_id, NIL for unrestricted, in the key); it has no foreign key to projects' levels by design.
-- NOT created here: project_statuses (U-F10-47, projects.status_id has no constraint until then), initiative_relations, initiative_projects, initiative_label_assignments and initiative_issue_labels
-- (U-F10-34, U-F10-52, U-F10-58 and a unit after the first release). Grants as in the projects file.
-- +goose Up
CREATE TABLE milestones (
  id uuid NOT NULL,
  workspace_id uuid NOT NULL,
  created_at timestamptz NOT NULL DEFAULT now(),
  updated_at timestamptz NOT NULL DEFAULT now(),
  archived_at timestamptz,
  deleted_at timestamptz,
  created_by_type text NOT NULL DEFAULT 'user' CHECK (created_by_type IN ('user', 'app', 'system', 'rule')),
  created_by_id uuid,
  project_id uuid NOT NULL,
  name text NOT NULL,
  description_text text,
  target_date date,
  sort_key text COLLATE "C" NOT NULL,
  scope_count int NOT NULL DEFAULT 0,
  completed_count int NOT NULL DEFAULT 0,
  scope_estimate numeric(12,2) NOT NULL DEFAULT 0,
  completed_estimate numeric(12,2) NOT NULL DEFAULT 0,
  progress_pct numeric(5,2) NOT NULL DEFAULT 0,
  restricted_count int NOT NULL DEFAULT 0,
  completed_at timestamptz,
  PRIMARY KEY (id),
  UNIQUE (workspace_id, id),
  FOREIGN KEY (workspace_id) REFERENCES workspaces (id) ON DELETE CASCADE,
  CONSTRAINT fk_milestones_project_id FOREIGN KEY (workspace_id, project_id) REFERENCES projects (workspace_id, id)
);

CREATE TRIGGER touch_updated_at BEFORE UPDATE ON milestones FOR EACH ROW EXECUTE FUNCTION set_updated_at();

CREATE UNIQUE INDEX ux_milestones_name ON milestones (project_id, lower(name)) WHERE deleted_at IS NULL;
CREATE INDEX ix_milestones_project ON milestones (workspace_id, project_id, sort_key, id) WHERE deleted_at IS NULL;
CREATE INDEX ix_milestones_target ON milestones (workspace_id, target_date) WHERE deleted_at IS NULL AND completed_at IS NULL;

CREATE TABLE project_updates (
  id uuid NOT NULL,
  workspace_id uuid NOT NULL,
  created_at timestamptz NOT NULL DEFAULT now(),
  updated_at timestamptz NOT NULL DEFAULT now(),
  created_by_type text NOT NULL DEFAULT 'user' CHECK (created_by_type IN ('user', 'app', 'system', 'rule')),
  created_by_id uuid,
  deleted_at timestamptz,
  project_id uuid NOT NULL,
  author_id uuid NOT NULL,
  health text NOT NULL CHECK (health IN ('on_track', 'at_risk', 'off_track')),
  body_json jsonb NOT NULL,
  body_text text NOT NULL,
  scope_snapshot jsonb NOT NULL DEFAULT '{}',
  is_system boolean NOT NULL DEFAULT false,
  edited_at timestamptz,
  search tsvector GENERATED ALWAYS AS (to_tsvector('simple', body_text)) STORED,
  PRIMARY KEY (id),
  UNIQUE (workspace_id, id),
  FOREIGN KEY (workspace_id) REFERENCES workspaces (id) ON DELETE CASCADE,
  CONSTRAINT fk_project_updates_project_id FOREIGN KEY (workspace_id, project_id) REFERENCES projects (workspace_id, id),
  CONSTRAINT fk_project_updates_author_id FOREIGN KEY (workspace_id, author_id) REFERENCES workspace_members (workspace_id, user_id)
);

CREATE TRIGGER touch_updated_at BEFORE UPDATE ON project_updates FOR EACH ROW EXECUTE FUNCTION set_updated_at();

CREATE INDEX ix_project_updates_search ON project_updates USING gin (search);
CREATE INDEX ix_project_updates_feed ON project_updates (workspace_id, project_id, created_at DESC, id DESC) WHERE deleted_at IS NULL;
CREATE INDEX ix_project_updates_author ON project_updates (workspace_id, author_id, created_at DESC);
CREATE INDEX ix_project_updates_human ON project_updates (workspace_id, project_id, is_system, created_at DESC) WHERE deleted_at IS NULL;

CREATE TABLE project_dependencies (
  id uuid NOT NULL,
  workspace_id uuid NOT NULL,
  created_at timestamptz NOT NULL DEFAULT now(),
  updated_at timestamptz NOT NULL DEFAULT now(),
  created_by_type text NOT NULL DEFAULT 'user' CHECK (created_by_type IN ('user', 'app', 'system', 'rule')),
  created_by_id uuid,
  blocker_project_id uuid NOT NULL,
  blocked_project_id uuid NOT NULL,
  anchor_blocker text NOT NULL DEFAULT 'end' CHECK (anchor_blocker IN ('start', 'end')),
  anchor_blocked text NOT NULL DEFAULT 'start' CHECK (anchor_blocked IN ('start', 'end')),
  PRIMARY KEY (id),
  UNIQUE (workspace_id, id),
  FOREIGN KEY (workspace_id) REFERENCES workspaces (id) ON DELETE CASCADE,
  UNIQUE (blocker_project_id, blocked_project_id),
  CHECK (blocker_project_id <> blocked_project_id),
  CONSTRAINT fk_project_dependencies_blocker_project_id FOREIGN KEY (workspace_id, blocker_project_id) REFERENCES projects (workspace_id, id),
  CONSTRAINT fk_project_dependencies_blocked_project_id FOREIGN KEY (workspace_id, blocked_project_id) REFERENCES projects (workspace_id, id)
);

CREATE TRIGGER touch_updated_at BEFORE UPDATE ON project_dependencies FOR EACH ROW EXECUTE FUNCTION set_updated_at();

CREATE INDEX ix_project_dependencies_blocked ON project_dependencies (workspace_id, blocked_project_id);
CREATE INDEX ix_project_dependencies_blocker ON project_dependencies (workspace_id, blocker_project_id);
CREATE FUNCTION planning.trg_project_dependencies_acyclic() RETURNS trigger LANGUAGE plpgsql SET search_path = pg_catalog, public AS $f$
BEGIN
  IF EXISTS (
    WITH RECURSIVE walk(id, depth) AS (
      SELECT NEW.blocked_project_id, 1
      UNION
      SELECT d.blocked_project_id, walk.depth + 1 FROM public.project_dependencies d
        JOIN walk ON d.blocker_project_id = walk.id WHERE d.workspace_id = NEW.workspace_id AND walk.depth < 1000
    ) SELECT 1 FROM walk WHERE id = NEW.blocker_project_id
  ) THEN
    RAISE EXCEPTION 'project dependency % -> % closes a cycle', NEW.blocker_project_id, NEW.blocked_project_id USING ERRCODE = '23514';
  END IF;
  RETURN NULL;
END
$f$;
CREATE CONSTRAINT TRIGGER project_dependencies_acyclic AFTER INSERT OR UPDATE OF blocker_project_id, blocked_project_id ON project_dependencies DEFERRABLE INITIALLY DEFERRED FOR EACH ROW EXECUTE FUNCTION planning.trg_project_dependencies_acyclic();

CREATE TABLE project_resources (
  id uuid NOT NULL,
  workspace_id uuid NOT NULL,
  created_at timestamptz NOT NULL DEFAULT now(),
  updated_at timestamptz NOT NULL DEFAULT now(),
  created_by_type text NOT NULL DEFAULT 'user' CHECK (created_by_type IN ('user', 'app', 'system', 'rule')),
  created_by_id uuid,
  project_id uuid NOT NULL,
  kind text NOT NULL CHECK (kind IN ('link', 'file')),
  title text NOT NULL,
  url text CHECK (char_length(url) <= 2048 AND url ~ '^https://'),
  file_id uuid,
  sort_key text COLLATE "C" NOT NULL,
  PRIMARY KEY (id),
  UNIQUE (workspace_id, id),
  FOREIGN KEY (workspace_id) REFERENCES workspaces (id) ON DELETE CASCADE,
  CHECK ((kind = 'link' AND url IS NOT NULL AND file_id IS NULL) OR (kind = 'file' AND file_id IS NOT NULL)),
  CONSTRAINT fk_project_resources_file_id FOREIGN KEY (workspace_id, file_id) REFERENCES files (workspace_id, id),
  CONSTRAINT fk_project_resources_project_id FOREIGN KEY (workspace_id, project_id) REFERENCES projects (workspace_id, id) ON DELETE CASCADE
);

CREATE TRIGGER touch_updated_at BEFORE UPDATE ON project_resources FOR EACH ROW EXECUTE FUNCTION set_updated_at();

CREATE INDEX ix_project_resources_project ON project_resources (workspace_id, project_id, sort_key, id);
CREATE INDEX ix_project_resources_file_id ON project_resources (workspace_id, file_id) WHERE file_id IS NOT NULL;

CREATE TABLE project_templates (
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
  description text,
  team_id uuid,
  definition jsonb NOT NULL,
  definition_schema_version smallint NOT NULL DEFAULT 1,
  is_default boolean NOT NULL DEFAULT false,
  sort_key text COLLATE "C" NOT NULL,
  PRIMARY KEY (id),
  UNIQUE (workspace_id, id),
  FOREIGN KEY (workspace_id) REFERENCES workspaces (id) ON DELETE CASCADE,
  CONSTRAINT fk_project_templates_team_id FOREIGN KEY (workspace_id, team_id) REFERENCES teams (workspace_id, id)
);

CREATE TRIGGER touch_updated_at BEFORE UPDATE ON project_templates FOR EACH ROW EXECUTE FUNCTION set_updated_at();

CREATE UNIQUE INDEX ux_project_templates_name ON project_templates (workspace_id, lower(name)) WHERE deleted_at IS NULL;
CREATE UNIQUE INDEX ux_project_templates_default ON project_templates (workspace_id, coalesce(team_id, '00000000-0000-0000-0000-000000000000'::uuid)) WHERE is_default;
CREATE INDEX ix_project_templates_team ON project_templates (workspace_id, team_id, sort_key);

CREATE TABLE project_snapshots (
  id uuid NOT NULL DEFAULT gen_random_uuid(),
  workspace_id uuid NOT NULL,
  project_id uuid NOT NULL,
  snapshot_date date NOT NULL,
  security_level_id uuid NOT NULL DEFAULT '00000000-0000-0000-0000-000000000000',
  scope_count int NOT NULL DEFAULT 0,
  started_count int NOT NULL DEFAULT 0,
  completed_count int NOT NULL DEFAULT 0,
  canceled_count int NOT NULL DEFAULT 0,
  scope_estimate numeric(12,2) NOT NULL DEFAULT 0,
  completed_estimate numeric(12,2) NOT NULL DEFAULT 0,
  target_date date,
  created_at timestamptz NOT NULL DEFAULT now(),
  UNIQUE (workspace_id, id),
  FOREIGN KEY (workspace_id) REFERENCES workspaces (id) ON DELETE CASCADE,
  PRIMARY KEY (project_id, snapshot_date, security_level_id),
  CONSTRAINT fk_project_snapshots_project_id FOREIGN KEY (workspace_id, project_id) REFERENCES projects (workspace_id, id)
);

CREATE TABLE initiatives (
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
  name text NOT NULL CHECK (char_length(name) BETWEEN 1 AND 200),
  slug text NOT NULL CHECK (slug ~ '^[a-z0-9-]{3,80}$'),
  summary text CHECK (char_length(summary) <= 255),
  description_json jsonb,
  description_text text,
  status text NOT NULL DEFAULT 'planned' CHECK (status IN ('proposed', 'planned', 'active', 'completed', 'canceled')),
  priority smallint NOT NULL DEFAULT 0 CHECK (priority BETWEEN 0 AND 4),
  priority_sort smallint GENERATED ALWAYS AS (CASE WHEN priority = 0 THEN 5 ELSE priority END) STORED,
  health text CHECK (health IN ('on_track', 'at_risk', 'off_track')),
  owner_id uuid,
  start_date date,
  target_date date,
  started_at timestamptz,
  completed_at timestamptz,
  canceled_at timestamptz,
  icon text,
  color text,
  sort_key text COLLATE "C" NOT NULL,
  latest_update_id uuid,
  latest_update_at timestamptz,
  search tsvector GENERATED ALWAYS AS (to_tsvector('simple', coalesce(name, '') || ' ' || coalesce(summary, '') || ' ' || coalesce(description_text, ''))) STORED,
  PRIMARY KEY (id),
  UNIQUE (workspace_id, id),
  FOREIGN KEY (workspace_id) REFERENCES workspaces (id) ON DELETE CASCADE,
  CHECK (target_date IS NULL OR start_date IS NULL OR target_date >= start_date),
  CONSTRAINT fk_initiatives_owner_id FOREIGN KEY (workspace_id, owner_id) REFERENCES workspace_members (workspace_id, user_id)
);

CREATE TRIGGER touch_updated_at BEFORE UPDATE ON initiatives FOR EACH ROW EXECUTE FUNCTION set_updated_at();

CREATE UNIQUE INDEX ux_initiatives_slug ON initiatives (workspace_id, lower(slug));
CREATE UNIQUE INDEX ux_initiatives_name ON initiatives (workspace_id, lower(name)) WHERE deleted_at IS NULL;
CREATE INDEX ix_initiatives_list ON initiatives (workspace_id, sort_key, id) WHERE archived_at IS NULL AND deleted_at IS NULL;
CREATE INDEX ix_initiatives_status ON initiatives (workspace_id, status, sort_key, id) WHERE archived_at IS NULL AND deleted_at IS NULL;
CREATE INDEX ix_initiatives_priority ON initiatives (workspace_id, priority_sort, sort_key, id) WHERE archived_at IS NULL AND deleted_at IS NULL;
CREATE INDEX ix_initiatives_owner ON initiatives (workspace_id, owner_id, status, id) WHERE archived_at IS NULL AND deleted_at IS NULL;
CREATE INDEX ix_initiatives_search ON initiatives USING gin (search);
CREATE INDEX ix_initiatives_import_job_id ON initiatives (workspace_id, import_job_id) WHERE import_job_id IS NOT NULL;
CREATE INDEX ix_initiatives_latest_update_id ON initiatives (workspace_id, latest_update_id) WHERE latest_update_id IS NOT NULL;

CREATE TABLE initiative_updates (
  id uuid NOT NULL,
  workspace_id uuid NOT NULL,
  created_at timestamptz NOT NULL DEFAULT now(),
  updated_at timestamptz NOT NULL DEFAULT now(),
  created_by_type text NOT NULL DEFAULT 'user' CHECK (created_by_type IN ('user', 'app', 'system', 'rule')),
  created_by_id uuid,
  deleted_at timestamptz,
  initiative_id uuid NOT NULL,
  author_id uuid NOT NULL,
  health text NOT NULL CHECK (health IN ('on_track', 'at_risk', 'off_track')),
  body_json jsonb NOT NULL,
  body_text text NOT NULL,
  scope_snapshot jsonb NOT NULL DEFAULT '{}',
  is_system boolean NOT NULL DEFAULT false,
  edited_at timestamptz,
  search tsvector GENERATED ALWAYS AS (to_tsvector('simple', body_text)) STORED,
  PRIMARY KEY (id),
  UNIQUE (workspace_id, id),
  FOREIGN KEY (workspace_id) REFERENCES workspaces (id) ON DELETE CASCADE,
  CONSTRAINT fk_initiative_updates_initiative_id FOREIGN KEY (workspace_id, initiative_id) REFERENCES initiatives (workspace_id, id),
  CONSTRAINT fk_initiative_updates_author_id FOREIGN KEY (workspace_id, author_id) REFERENCES workspace_members (workspace_id, user_id)
);

CREATE TRIGGER touch_updated_at BEFORE UPDATE ON initiative_updates FOR EACH ROW EXECUTE FUNCTION set_updated_at();

CREATE INDEX ix_initiative_updates_feed ON initiative_updates (workspace_id, initiative_id, created_at DESC, id DESC) WHERE deleted_at IS NULL;
CREATE INDEX ix_initiative_updates_author ON initiative_updates (workspace_id, author_id, created_at DESC);
CREATE INDEX ix_initiative_updates_human ON initiative_updates (workspace_id, initiative_id, is_system, created_at DESC) WHERE deleted_at IS NULL;
CREATE INDEX ix_initiative_updates_search ON initiative_updates USING gin (search);

ALTER TABLE projects ADD CONSTRAINT fk_projects_template_id FOREIGN KEY (workspace_id, template_id) REFERENCES project_templates (workspace_id, id) NOT VALID;
ALTER TABLE projects VALIDATE CONSTRAINT fk_projects_template_id;
ALTER TABLE projects ADD CONSTRAINT fk_projects_latest_update_id FOREIGN KEY (workspace_id, latest_update_id) REFERENCES project_updates (workspace_id, id) DEFERRABLE INITIALLY DEFERRED NOT VALID;
ALTER TABLE projects VALIDATE CONSTRAINT fk_projects_latest_update_id;
ALTER TABLE initiatives ADD CONSTRAINT fk_initiatives_latest_update_id FOREIGN KEY (workspace_id, latest_update_id) REFERENCES initiative_updates (workspace_id, id) DEFERRABLE INITIALLY DEFERRED NOT VALID;
ALTER TABLE initiatives VALIDATE CONSTRAINT fk_initiatives_latest_update_id;
REVOKE ALL ON FUNCTION planning.trg_project_dependencies_acyclic() FROM PUBLIC;

REVOKE ALL ON milestones, project_updates, project_dependencies, project_resources, project_templates, project_snapshots, initiatives, initiative_updates FROM PUBLIC;

GRANT SELECT, INSERT, UPDATE, DELETE ON milestones, project_updates, project_dependencies, project_resources, project_templates, project_snapshots, initiatives, initiative_updates TO draqen_app;
