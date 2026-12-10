-- +module: config
-- +phase: expand
-- Owner: F03 (F03-37, data-model 03 section 12 step 4). team_issue_types (3.6), status_visibility (3.7) and status_deletion_plans (3.8).
-- Foreign keys created here: teams, roles, groups (module identity, earlier), jobs (platform). NOT created here (the module that creates the parent adds each NOT VALID, then
-- VALIDATE; design note 5.3): workflow_id and status_id to workflows and statuses (workflow), issue_type_id and default_template_id to issue_types and issue_templates (issues),
-- sla_policy_id to sla_policies (sla).
-- team_issue_types has the natural key (team_id, issue_type_id) and no id: surrogate id with a gen_random_uuid() default, never read, for UNIQUE (workspace_id, id) (the pattern of
-- team_members). Types are archived, not deleted, so no cascade and no DELETE grant.
-- status_deletion_plans: at most one queued or running plan per status; retention 2 years (the purge job deletes as draqen_app under RLS).
-- Grants (draqen_app only): team_issue_types are read, created and edited; visibility rows are read, created and deleted (a row is a hidden status); plans are read, created,
-- progressed and purged.
-- +goose Up
CREATE TABLE team_issue_types (
  workspace_id uuid NOT NULL,
  team_id uuid NOT NULL,
  issue_type_id uuid NOT NULL,
  workflow_id uuid NOT NULL,
  enabled boolean NOT NULL DEFAULT true,
  position int NOT NULL DEFAULT 0,
  default_template_id uuid,
  sla_policy_id uuid,
  created_at timestamptz NOT NULL DEFAULT now(),
  updated_at timestamptz NOT NULL DEFAULT now(),
  version int NOT NULL DEFAULT 1,
  id uuid NOT NULL DEFAULT gen_random_uuid(),
  PRIMARY KEY (team_id, issue_type_id),
  UNIQUE (workspace_id, id),
  UNIQUE (workspace_id, team_id, issue_type_id),
  FOREIGN KEY (workspace_id) REFERENCES workspaces (id) ON DELETE CASCADE,
  CONSTRAINT fk_team_issue_types_team_id FOREIGN KEY (workspace_id, team_id) REFERENCES teams (workspace_id, id)
);
CREATE INDEX ix_team_issue_types_workflow ON team_issue_types (workspace_id, workflow_id);
CREATE INDEX ix_team_issue_types_picker ON team_issue_types (workspace_id, team_id, position) WHERE enabled;
CREATE INDEX ix_team_issue_types_issue_type ON team_issue_types (workspace_id, issue_type_id);
CREATE INDEX ix_team_issue_types_sla_policy ON team_issue_types (workspace_id, sla_policy_id) WHERE sla_policy_id IS NOT NULL;
CREATE INDEX ix_team_issue_types_template ON team_issue_types (workspace_id, default_template_id) WHERE default_template_id IS NOT NULL;

CREATE TABLE status_visibility (
  id uuid NOT NULL,
  workspace_id uuid NOT NULL,
  team_id uuid NOT NULL,
  status_id uuid NOT NULL,
  subject_type text NOT NULL,
  role_id uuid,
  group_id uuid,
  member_type text,
  created_at timestamptz NOT NULL DEFAULT now(),
  PRIMARY KEY (id),
  UNIQUE (workspace_id, id),
  CONSTRAINT uq_status_visibility_subject UNIQUE NULLS NOT DISTINCT (team_id, status_id, subject_type, role_id, group_id, member_type),
  FOREIGN KEY (workspace_id) REFERENCES workspaces (id) ON DELETE CASCADE,
  CONSTRAINT fk_status_visibility_team_id FOREIGN KEY (workspace_id, team_id) REFERENCES teams (workspace_id, id),
  CONSTRAINT fk_status_visibility_role_id FOREIGN KEY (workspace_id, role_id) REFERENCES roles (workspace_id, id),
  CONSTRAINT fk_status_visibility_group_id FOREIGN KEY (workspace_id, group_id) REFERENCES groups (workspace_id, id),
  CHECK (subject_type IN ('everyone', 'role', 'group', 'member_type')),
  CHECK (member_type IS NULL OR member_type IN ('internal', 'customer', 'guest')),
  CHECK ((subject_type = 'everyone' AND role_id IS NULL AND group_id IS NULL AND member_type IS NULL)
    OR (subject_type = 'role' AND role_id IS NOT NULL AND group_id IS NULL AND member_type IS NULL)
    OR (subject_type = 'group' AND group_id IS NOT NULL AND role_id IS NULL AND member_type IS NULL)
    OR (subject_type = 'member_type' AND member_type IS NOT NULL AND role_id IS NULL AND group_id IS NULL))
);
CREATE INDEX ix_status_visibility_team_status ON status_visibility (team_id, status_id);
CREATE INDEX ix_status_visibility_status_id ON status_visibility (workspace_id, status_id);
CREATE INDEX ix_status_visibility_role_id ON status_visibility (workspace_id, role_id) WHERE role_id IS NOT NULL;
CREATE INDEX ix_status_visibility_group_id ON status_visibility (workspace_id, group_id) WHERE group_id IS NOT NULL;

CREATE TABLE status_deletion_plans (
  id uuid NOT NULL,
  workspace_id uuid NOT NULL,
  workflow_id uuid NOT NULL,
  status_id uuid NOT NULL,
  replacements jsonb NOT NULL,
  issue_count int NOT NULL DEFAULT 0,
  impact jsonb NOT NULL DEFAULT '{}',
  status text NOT NULL DEFAULT 'planned',
  job_id uuid,
  moved_count int NOT NULL DEFAULT 0,
  failed_count int NOT NULL DEFAULT 0,
  error text,
  requested_by_id uuid NOT NULL,
  started_at timestamptz,
  finished_at timestamptz,
  created_at timestamptz NOT NULL DEFAULT now(),
  PRIMARY KEY (id),
  UNIQUE (workspace_id, id),
  FOREIGN KEY (workspace_id) REFERENCES workspaces (id) ON DELETE CASCADE,
  CONSTRAINT fk_status_deletion_plans_job_id FOREIGN KEY (workspace_id, job_id) REFERENCES jobs (workspace_id, id),
  CHECK (status IN ('planned', 'queued', 'running', 'completed', 'failed', 'cancelled'))
);
CREATE UNIQUE INDEX uq_status_deletion_plans_active ON status_deletion_plans (status_id) WHERE status IN ('queued', 'running');
CREATE INDEX ix_status_deletion_plans_status ON status_deletion_plans (workspace_id, status_id);
CREATE INDEX ix_status_deletion_plans_monitor ON status_deletion_plans (workspace_id, status, created_at);
CREATE INDEX ix_status_deletion_plans_workflow_id ON status_deletion_plans (workspace_id, workflow_id);
CREATE INDEX ix_status_deletion_plans_job_id ON status_deletion_plans (workspace_id, job_id) WHERE job_id IS NOT NULL;

CREATE TRIGGER touch_updated_at BEFORE UPDATE ON team_issue_types FOR EACH ROW EXECUTE FUNCTION set_updated_at();

REVOKE ALL ON team_issue_types, status_visibility, status_deletion_plans FROM PUBLIC;
GRANT SELECT ON team_issue_types TO draqen_app;
GRANT INSERT ON team_issue_types TO draqen_app;
GRANT UPDATE (workflow_id, enabled, position, default_template_id, sla_policy_id, version, updated_at) ON team_issue_types TO draqen_app;
GRANT SELECT ON status_visibility TO draqen_app;
GRANT INSERT ON status_visibility TO draqen_app;
GRANT DELETE ON status_visibility TO draqen_app;
GRANT SELECT ON status_deletion_plans TO draqen_app;
GRANT INSERT ON status_deletion_plans TO draqen_app;
GRANT UPDATE (replacements, issue_count, impact, status, job_id, moved_count, failed_count, error, started_at, finished_at) ON status_deletion_plans TO draqen_app;
GRANT DELETE ON status_deletion_plans TO draqen_app;
