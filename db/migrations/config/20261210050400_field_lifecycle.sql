-- +module: config
-- +phase: expand
-- Owner: F03 (F03-37, data-model 03 section 12 step 6). field_change_jobs (3.13), field_change_backups (3.14) and config_references (3.16).
-- Foreign keys created here: field_id to custom_field_defs, job_id to jobs (platform), the backups to their job (ON DELETE CASCADE). NOT created here (module issues adds it NOT VALID,
-- then VALIDATE): field_change_backups.issue_id to issues. config_references has no foreign key by design (polymorphic referrer and target, 3.16).
-- field_change_backups has the natural key (job_id, issue_id) and no id: surrogate id with a gen_random_uuid() default, never read, for UNIQUE (workspace_id, id). No updated_at
-- (3.14). At most one queued or running job per field (3.13).
-- Retention (the sweepers delete as draqen_app under RLS): field_change_jobs 1 year, backups until the rollback window ends. Grants (draqen_app only): jobs are read, created,
-- progressed and purged; backups are read, written and purged (never edited); references are read, written and deleted by the owner's replace helper.
-- +goose Up
CREATE TABLE field_change_jobs (
  id uuid NOT NULL,
  workspace_id uuid NOT NULL,
  field_id uuid NOT NULL,
  kind text NOT NULL,
  status text NOT NULL DEFAULT 'previewed',
  params jsonb NOT NULL,
  preview jsonb,
  processed int NOT NULL DEFAULT 0,
  failed int NOT NULL DEFAULT 0,
  job_id uuid,
  rollback_until timestamptz,
  requested_by_id uuid NOT NULL,
  started_at timestamptz,
  finished_at timestamptz,
  error text,
  created_at timestamptz NOT NULL DEFAULT now(),
  PRIMARY KEY (id),
  UNIQUE (workspace_id, id),
  FOREIGN KEY (workspace_id) REFERENCES workspaces (id) ON DELETE CASCADE,
  CONSTRAINT fk_field_change_jobs_field_id FOREIGN KEY (workspace_id, field_id) REFERENCES custom_field_defs (workspace_id, id),
  CONSTRAINT fk_field_change_jobs_job_id FOREIGN KEY (workspace_id, job_id) REFERENCES jobs (workspace_id, id),
  CHECK (kind IN ('convert', 'backfill')),
  CHECK (status IN ('previewed', 'queued', 'running', 'completed', 'failed', 'rolled_back', 'expired', 'cancelled'))
);
CREATE UNIQUE INDEX uq_field_change_jobs_active ON field_change_jobs (field_id) WHERE status IN ('queued', 'running');
CREATE INDEX ix_field_change_jobs_field ON field_change_jobs (workspace_id, field_id, created_at DESC);
CREATE INDEX ix_field_change_jobs_monitor ON field_change_jobs (workspace_id, status);
CREATE INDEX ix_field_change_jobs_expiry ON field_change_jobs (rollback_until) WHERE status = 'completed' AND kind = 'convert';
CREATE INDEX ix_field_change_jobs_job_id ON field_change_jobs (workspace_id, job_id) WHERE job_id IS NOT NULL;

CREATE TABLE field_change_backups (
  job_id uuid NOT NULL,
  workspace_id uuid NOT NULL,
  issue_id uuid NOT NULL,
  old_value jsonb,
  created_at timestamptz NOT NULL DEFAULT now(),
  id uuid NOT NULL DEFAULT gen_random_uuid(),
  PRIMARY KEY (job_id, issue_id),
  UNIQUE (workspace_id, id),
  FOREIGN KEY (workspace_id) REFERENCES workspaces (id) ON DELETE CASCADE,
  CONSTRAINT fk_field_change_backups_job_id FOREIGN KEY (workspace_id, job_id) REFERENCES field_change_jobs (workspace_id, id) ON DELETE CASCADE
);
CREATE INDEX ix_field_change_backups_issue_id ON field_change_backups (workspace_id, issue_id);

CREATE TABLE config_references (
  id uuid NOT NULL,
  workspace_id uuid NOT NULL,
  referrer_type text NOT NULL,
  referrer_id uuid NOT NULL,
  target_type text NOT NULL,
  target_id uuid NOT NULL,
  ref_path text NOT NULL,
  PRIMARY KEY (id),
  UNIQUE (workspace_id, id),
  CONSTRAINT uq_config_references_ref UNIQUE (workspace_id, referrer_type, referrer_id, target_type, target_id, ref_path),
  FOREIGN KEY (workspace_id) REFERENCES workspaces (id) ON DELETE CASCADE,
  CHECK (referrer_type IN ('rule', 'saved_view', 'dashboard_widget', 'webhook', 'issue_template', 'workflow_gate', 'field_config', 'sla_policy', 'team_issue_type', 'macro', 'channel_route', 'blueprint')),
  CHECK (target_type IN ('status', 'field', 'field_option', 'workflow', 'issue_type', 'label'))
);
CREATE INDEX ix_config_references_target ON config_references (workspace_id, target_type, target_id);
CREATE INDEX ix_config_references_referrer ON config_references (workspace_id, referrer_type, referrer_id);

REVOKE ALL ON field_change_jobs, field_change_backups, config_references FROM PUBLIC;
GRANT SELECT ON field_change_jobs TO draqen_app;
GRANT INSERT ON field_change_jobs TO draqen_app;
GRANT UPDATE (status, params, preview, processed, failed, job_id, rollback_until, started_at, finished_at, error) ON field_change_jobs TO draqen_app;
GRANT DELETE ON field_change_jobs TO draqen_app;
GRANT SELECT ON field_change_backups TO draqen_app;
GRANT INSERT ON field_change_backups TO draqen_app;
GRANT DELETE ON field_change_backups TO draqen_app;
GRANT SELECT ON config_references TO draqen_app;
GRANT INSERT ON config_references TO draqen_app;
GRANT DELETE ON config_references TO draqen_app;
