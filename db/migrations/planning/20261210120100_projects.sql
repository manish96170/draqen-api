-- +module: planning
-- +phase: expand
-- Owner: F10 (F10-92, data-model 04 section 19 step 2). projects (5.1), project_teams (5.2), project_members (5.3), project_labels and project_label_assignments (5.4) and
-- project_subscribers (5.9). Surrogate keys: the join tables project_teams, project_members, project_label_assignments and project_subscribers keep their natural primary key and get
-- an id column with a gen_random_uuid() default, never read, only for UNIQUE (workspace_id, id) (the convention of the identity, config and issues modules).
-- Deferred or absent foreign keys (see the PR): projects.status_id has no foreign key because project_statuses (5.12) is created by U-F10-47, which adds the constraint; import_job_id has
-- none because import_jobs is a platform table of F00-U106 that is not merged; projects.latest_update_id is added by the project_children file (project_updates is created there).
-- Check constraints follow the data model; progress counters are maintained by the analytics consumer, never by a trigger of this module.
-- Grants (draqen_app only): SELECT, INSERT, UPDATE and DELETE on every table of the module (DELETE is the retention purge of soft-deleted rows and the removal of join rows).
-- +goose Up
CREATE TABLE projects (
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
  status_id uuid NOT NULL,
  status_category text NOT NULL DEFAULT 'backlog' CHECK (status_category IN ('backlog', 'planned', 'started', 'completed', 'canceled')),
  converted_from_issue_id uuid,
  health text CHECK (health IN ('on_track', 'at_risk', 'off_track')),
  health_source text NOT NULL DEFAULT 'manual' CHECK (health_source IN ('manual', 'auto_suggested')),
  priority smallint NOT NULL DEFAULT 0 CHECK (priority BETWEEN 0 AND 4),
  priority_sort smallint GENERATED ALWAYS AS (CASE WHEN priority = 0 THEN 5 ELSE priority END) STORED,
  lead_id uuid,
  start_date date,
  target_date date,
  started_at timestamptz,
  completed_at timestamptz,
  canceled_at timestamptz,
  icon text,
  color text,
  sort_key text COLLATE "C" NOT NULL,
  template_id uuid,
  visibility text NOT NULL DEFAULT 'internal' CHECK (visibility IN ('internal', 'customer_visible')),
  custom jsonb NOT NULL DEFAULT '{}',
  progress_basis text CHECK (progress_basis IN ('issue_count', 'estimate')),
  scope_count int NOT NULL DEFAULT 0,
  started_count int NOT NULL DEFAULT 0,
  completed_count int NOT NULL DEFAULT 0,
  canceled_count int NOT NULL DEFAULT 0,
  scope_estimate numeric(12,2) NOT NULL DEFAULT 0,
  completed_estimate numeric(12,2) NOT NULL DEFAULT 0,
  progress_pct numeric(5,2) NOT NULL DEFAULT 0 CHECK (progress_pct BETWEEN 0 AND 100),
  progress_updated_at timestamptz,
  restricted_count int NOT NULL DEFAULT 0,
  latest_update_id uuid,
  latest_update_at timestamptz,
  search tsvector GENERATED ALWAYS AS (to_tsvector('simple', coalesce(name, '') || ' ' || coalesce(summary, '') || ' ' || coalesce(description_text, ''))) STORED,
  PRIMARY KEY (id),
  UNIQUE (workspace_id, id),
  FOREIGN KEY (workspace_id) REFERENCES workspaces (id) ON DELETE CASCADE,
  CHECK (target_date IS NULL OR start_date IS NULL OR target_date >= start_date),
  CONSTRAINT fk_projects_converted_from_issue_id FOREIGN KEY (workspace_id, converted_from_issue_id) REFERENCES issues (workspace_id, id) ON DELETE SET NULL (converted_from_issue_id),
  CONSTRAINT fk_projects_lead_id FOREIGN KEY (workspace_id, lead_id) REFERENCES workspace_members (workspace_id, user_id)
);

CREATE TRIGGER touch_updated_at BEFORE UPDATE ON projects FOR EACH ROW EXECUTE FUNCTION set_updated_at();

CREATE UNIQUE INDEX ux_projects_slug ON projects (workspace_id, lower(slug));
CREATE UNIQUE INDEX ux_projects_name ON projects (workspace_id, lower(name)) WHERE deleted_at IS NULL;
CREATE INDEX ix_projects_list ON projects (workspace_id, sort_key, id) WHERE archived_at IS NULL AND deleted_at IS NULL;
CREATE INDEX ix_projects_status ON projects (workspace_id, status_category, status_id, sort_key, id) WHERE archived_at IS NULL AND deleted_at IS NULL;
CREATE INDEX ix_projects_lead ON projects (workspace_id, lead_id, status_category, id) WHERE archived_at IS NULL AND deleted_at IS NULL;
CREATE INDEX ix_projects_health ON projects (workspace_id, health, id) WHERE archived_at IS NULL AND deleted_at IS NULL;
CREATE INDEX ix_projects_priority ON projects (workspace_id, priority_sort, sort_key, id) WHERE archived_at IS NULL AND deleted_at IS NULL;
CREATE INDEX ix_projects_target_date ON projects (workspace_id, target_date NULLS LAST, id) WHERE archived_at IS NULL AND deleted_at IS NULL;
CREATE INDEX ix_projects_window ON projects (workspace_id, start_date, target_date) WHERE archived_at IS NULL AND deleted_at IS NULL;
CREATE INDEX ix_projects_customer_roadmap ON projects (workspace_id, visibility, start_date, target_date) WHERE archived_at IS NULL AND deleted_at IS NULL AND visibility = 'customer_visible';
CREATE INDEX ix_projects_converted_from ON projects (workspace_id, converted_from_issue_id) WHERE converted_from_issue_id IS NOT NULL;
CREATE INDEX ix_projects_custom ON projects USING gin (custom jsonb_path_ops) WHERE deleted_at IS NULL;
CREATE INDEX ix_projects_updated ON projects (workspace_id, updated_at DESC, id DESC);
CREATE INDEX ix_projects_created ON projects (workspace_id, created_at DESC, id DESC);
CREATE INDEX ix_projects_search ON projects USING gin (search);
CREATE INDEX ix_projects_name_trgm ON projects USING gin (name gin_trgm_ops);
CREATE INDEX ix_projects_import_job_id ON projects (workspace_id, import_job_id) WHERE import_job_id IS NOT NULL;
CREATE INDEX ix_projects_template_id ON projects (workspace_id, template_id) WHERE template_id IS NOT NULL;
CREATE INDEX ix_projects_status_id ON projects (workspace_id, status_id);

CREATE TABLE project_teams (
  id uuid NOT NULL DEFAULT gen_random_uuid(),
  workspace_id uuid NOT NULL,
  project_id uuid NOT NULL,
  team_id uuid NOT NULL,
  is_primary boolean NOT NULL DEFAULT false,
  added_at timestamptz NOT NULL DEFAULT now(),
  UNIQUE (workspace_id, id),
  FOREIGN KEY (workspace_id) REFERENCES workspaces (id) ON DELETE CASCADE,
  PRIMARY KEY (project_id, team_id),
  CONSTRAINT fk_project_teams_project_id FOREIGN KEY (workspace_id, project_id) REFERENCES projects (workspace_id, id),
  CONSTRAINT fk_project_teams_team_id FOREIGN KEY (workspace_id, team_id) REFERENCES teams (workspace_id, id)
);

CREATE UNIQUE INDEX ux_project_teams_primary ON project_teams (project_id) WHERE is_primary;
CREATE INDEX ix_project_teams_team ON project_teams (workspace_id, team_id, project_id);

CREATE TABLE project_members (
  id uuid NOT NULL DEFAULT gen_random_uuid(),
  workspace_id uuid NOT NULL,
  project_id uuid NOT NULL,
  user_id uuid NOT NULL,
  added_by_id uuid,
  added_at timestamptz NOT NULL DEFAULT now(),
  UNIQUE (workspace_id, id),
  FOREIGN KEY (workspace_id) REFERENCES workspaces (id) ON DELETE CASCADE,
  PRIMARY KEY (project_id, user_id),
  CONSTRAINT fk_project_members_project_id FOREIGN KEY (workspace_id, project_id) REFERENCES projects (workspace_id, id),
  CONSTRAINT fk_project_members_user_id FOREIGN KEY (workspace_id, user_id) REFERENCES workspace_members (workspace_id, user_id),
  CONSTRAINT fk_project_members_added_by_id FOREIGN KEY (workspace_id, added_by_id) REFERENCES workspace_members (workspace_id, user_id)
);

CREATE INDEX ix_project_members_user ON project_members (workspace_id, user_id, project_id);
CREATE INDEX ix_project_members_added_by_id ON project_members (workspace_id, added_by_id) WHERE added_by_id IS NOT NULL;

CREATE TABLE project_labels (
  id uuid NOT NULL,
  workspace_id uuid NOT NULL,
  created_at timestamptz NOT NULL DEFAULT now(),
  updated_at timestamptz NOT NULL DEFAULT now(),
  name text NOT NULL,
  color text NOT NULL DEFAULT '#888888',
  applies_to text[] NOT NULL DEFAULT '{project}' CHECK (applies_to <@ array['project', 'initiative']::text[] AND cardinality(applies_to) >= 1),
  description text,
  sort_key text COLLATE "C" NOT NULL,
  archived_at timestamptz,
  PRIMARY KEY (id),
  UNIQUE (workspace_id, id),
  FOREIGN KEY (workspace_id) REFERENCES workspaces (id) ON DELETE CASCADE
);

CREATE TRIGGER touch_updated_at BEFORE UPDATE ON project_labels FOR EACH ROW EXECUTE FUNCTION set_updated_at();

CREATE UNIQUE INDEX ux_project_labels_name ON project_labels (workspace_id, lower(name)) WHERE archived_at IS NULL;
CREATE INDEX ix_project_labels_sort ON project_labels (workspace_id, sort_key);

CREATE TABLE project_label_assignments (
  id uuid NOT NULL DEFAULT gen_random_uuid(),
  workspace_id uuid NOT NULL,
  project_id uuid NOT NULL,
  label_id uuid NOT NULL,
  added_at timestamptz NOT NULL DEFAULT now(),
  UNIQUE (workspace_id, id),
  FOREIGN KEY (workspace_id) REFERENCES workspaces (id) ON DELETE CASCADE,
  PRIMARY KEY (project_id, label_id),
  CONSTRAINT fk_project_label_assignments_project_id FOREIGN KEY (workspace_id, project_id) REFERENCES projects (workspace_id, id),
  CONSTRAINT fk_project_label_assignments_label_id FOREIGN KEY (workspace_id, label_id) REFERENCES project_labels (workspace_id, id) ON DELETE CASCADE
);

CREATE INDEX ix_project_label_assignments_label ON project_label_assignments (workspace_id, label_id, project_id);

CREATE TABLE project_subscribers (
  id uuid NOT NULL DEFAULT gen_random_uuid(),
  workspace_id uuid NOT NULL,
  project_id uuid NOT NULL,
  user_id uuid NOT NULL,
  source text NOT NULL DEFAULT 'manual' CHECK (source IN ('manual', 'member', 'lead', 'mention', 'auto')),
  created_at timestamptz NOT NULL DEFAULT now(),
  UNIQUE (workspace_id, id),
  FOREIGN KEY (workspace_id) REFERENCES workspaces (id) ON DELETE CASCADE,
  PRIMARY KEY (project_id, user_id),
  CONSTRAINT fk_project_subscribers_project_id FOREIGN KEY (workspace_id, project_id) REFERENCES projects (workspace_id, id),
  CONSTRAINT fk_project_subscribers_user_id FOREIGN KEY (workspace_id, user_id) REFERENCES workspace_members (workspace_id, user_id)
);

CREATE INDEX ix_project_subscribers_user ON project_subscribers (workspace_id, user_id);

REVOKE ALL ON projects, project_teams, project_members, project_labels, project_label_assignments, project_subscribers FROM PUBLIC;

GRANT SELECT, INSERT, UPDATE, DELETE ON projects, project_teams, project_members, project_labels, project_label_assignments, project_subscribers TO draqen_app;
