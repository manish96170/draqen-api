-- +module: cycles
-- +phase: expand
-- Owner: F11 module, written by F10 (F10-92, data-model 04 section 19 steps 4 and 11a; lane D writes lane C's module as the base files of decision C allow). cycles (6.1) with the
-- btree_gist exclusion constraint that forbids two overlapping cycles (cycle plus cooldown) per team, cycle_snapshots (6.2), member_capacity (6.3), cycle_completions and
-- cycle_completion_items (6.4). The step-13a security level dimension is part of the key of cycle_snapshots from the start (security_level_id, NIL for unrestricted, no foreign key by
-- design) and cycles carries restricted_count and completion_undone_at (step 11a).
-- Deferred or absent foreign keys (see the PR): cycles.review_document_id is added by the docs module (cycles come first, documents later: option (b)); cycles.import_job_id has none
-- (import_jobs is a platform table of F00-U106, not merged); cycle_completion_items.prev_status_id has none (statuses belongs to the workflow module, F06-01, not merged).
-- Grants (draqen_app only): SELECT, INSERT, UPDATE and DELETE on every table of the module. RLS: ENABLE, FORCE and ws_isolation on all five tables.
-- +goose Up
CREATE EXTENSION IF NOT EXISTS btree_gist;

CREATE TABLE cycles (
  id uuid NOT NULL,
  workspace_id uuid NOT NULL,
  created_at timestamptz NOT NULL DEFAULT now(),
  updated_at timestamptz NOT NULL DEFAULT now(),
  archived_at timestamptz,
  deleted_at timestamptz,
  version int NOT NULL DEFAULT 1,
  origin text NOT NULL DEFAULT 'native' CHECK (origin IN ('native', 'imported', 'synced')),
  origin_source text,
  import_job_id uuid,
  created_by_type text NOT NULL DEFAULT 'user' CHECK (created_by_type IN ('user', 'app', 'system', 'rule')),
  created_by_id uuid,
  team_id uuid NOT NULL,
  number int NOT NULL,
  name text,
  description_text text,
  starts_at timestamptz NOT NULL,
  ends_at timestamptz NOT NULL,
  cooldown_ends_at timestamptz NOT NULL,
  completed_at timestamptz,
  auto_created boolean NOT NULL DEFAULT false,
  review_document_id uuid,
  capacity_unit text NOT NULL DEFAULT 'points' CHECK (capacity_unit IN ('points', 'hours', 'issues')),
  scope_count int NOT NULL DEFAULT 0,
  started_count int NOT NULL DEFAULT 0,
  completed_count int NOT NULL DEFAULT 0,
  canceled_count int NOT NULL DEFAULT 0,
  scope_estimate numeric(12,2) NOT NULL DEFAULT 0,
  completed_estimate numeric(12,2) NOT NULL DEFAULT 0,
  scope_added_count int NOT NULL DEFAULT 0,
  scope_removed_count int NOT NULL DEFAULT 0,
  capacity_total numeric(10,2) NOT NULL DEFAULT 0,
  completion_undone_at timestamptz,
  restricted_count int NOT NULL DEFAULT 0,
  PRIMARY KEY (id),
  UNIQUE (workspace_id, id),
  FOREIGN KEY (workspace_id) REFERENCES workspaces (id) ON DELETE CASCADE,
  CHECK (ends_at > starts_at),
  CHECK (cooldown_ends_at >= ends_at),
  UNIQUE (team_id, number),
  CONSTRAINT cycles_no_overlap EXCLUDE USING gist (workspace_id WITH =, team_id WITH =, tstzrange(starts_at, cooldown_ends_at, '[)') WITH &&) WHERE (deleted_at IS NULL),
  CONSTRAINT fk_cycles_team_id FOREIGN KEY (workspace_id, team_id) REFERENCES teams (workspace_id, id)
);

CREATE TRIGGER touch_updated_at BEFORE UPDATE ON cycles FOR EACH ROW EXECUTE FUNCTION set_updated_at();

CREATE INDEX ix_cycles_team_list ON cycles (workspace_id, team_id, starts_at DESC, id DESC) WHERE deleted_at IS NULL;
CREATE INDEX ix_cycles_due ON cycles (workspace_id, ends_at) WHERE completed_at IS NULL AND deleted_at IS NULL;
CREATE INDEX ix_cycles_next ON cycles (workspace_id, team_id, cooldown_ends_at) WHERE deleted_at IS NULL;
CREATE INDEX ix_cycles_import_job_id ON cycles (workspace_id, import_job_id) WHERE import_job_id IS NOT NULL;
CREATE INDEX ix_cycles_review_document_id ON cycles (workspace_id, review_document_id) WHERE review_document_id IS NOT NULL;

CREATE TABLE cycle_snapshots (
  id uuid NOT NULL DEFAULT gen_random_uuid(),
  workspace_id uuid NOT NULL,
  cycle_id uuid NOT NULL,
  snapshot_date date NOT NULL,
  security_level_id uuid NOT NULL DEFAULT '00000000-0000-0000-0000-000000000000',
  scope_count int NOT NULL DEFAULT 0,
  unstarted_count int NOT NULL DEFAULT 0,
  started_count int NOT NULL DEFAULT 0,
  completed_count int NOT NULL DEFAULT 0,
  canceled_count int NOT NULL DEFAULT 0,
  scope_estimate numeric(12,2) NOT NULL DEFAULT 0,
  started_estimate numeric(12,2) NOT NULL DEFAULT 0,
  completed_estimate numeric(12,2) NOT NULL DEFAULT 0,
  scope_added_count int NOT NULL DEFAULT 0,
  scope_removed_count int NOT NULL DEFAULT 0,
  capacity_total numeric(10,2),
  by_status jsonb NOT NULL DEFAULT '{}',
  is_final boolean NOT NULL DEFAULT false,
  computed_at timestamptz NOT NULL DEFAULT now(),
  created_at timestamptz NOT NULL DEFAULT now(),
  UNIQUE (workspace_id, id),
  FOREIGN KEY (workspace_id) REFERENCES workspaces (id) ON DELETE CASCADE,
  PRIMARY KEY (cycle_id, snapshot_date, security_level_id),
  CONSTRAINT fk_cycle_snapshots_cycle_id FOREIGN KEY (workspace_id, cycle_id) REFERENCES cycles (workspace_id, id)
);

CREATE INDEX ix_cycle_snapshots_date ON cycle_snapshots (workspace_id, snapshot_date);

CREATE TABLE member_capacity (
  id uuid NOT NULL,
  workspace_id uuid NOT NULL,
  created_at timestamptz NOT NULL DEFAULT now(),
  updated_at timestamptz NOT NULL DEFAULT now(),
  cycle_id uuid NOT NULL,
  user_id uuid NOT NULL,
  capacity numeric(8,2) NOT NULL CHECK (capacity >= 0),
  unit text NOT NULL,
  availability_pct smallint NOT NULL DEFAULT 100 CHECK (availability_pct BETWEEN 0 AND 100),
  time_off_days numeric(4,1) NOT NULL DEFAULT 0,
  note text,
  set_by_id uuid,
  auto_copied boolean NOT NULL DEFAULT false,
  PRIMARY KEY (id),
  UNIQUE (workspace_id, id),
  FOREIGN KEY (workspace_id) REFERENCES workspaces (id) ON DELETE CASCADE,
  UNIQUE (cycle_id, user_id),
  CONSTRAINT fk_member_capacity_cycle_id FOREIGN KEY (workspace_id, cycle_id) REFERENCES cycles (workspace_id, id),
  CONSTRAINT fk_member_capacity_user_id FOREIGN KEY (workspace_id, user_id) REFERENCES workspace_members (workspace_id, user_id) ON DELETE CASCADE,
  CONSTRAINT fk_member_capacity_set_by_id FOREIGN KEY (workspace_id, set_by_id) REFERENCES workspace_members (workspace_id, user_id)
);

CREATE TRIGGER touch_updated_at BEFORE UPDATE ON member_capacity FOR EACH ROW EXECUTE FUNCTION set_updated_at();

CREATE INDEX ix_member_capacity_user ON member_capacity (workspace_id, user_id, cycle_id);
CREATE INDEX ix_member_capacity_set_by_id ON member_capacity (workspace_id, set_by_id) WHERE set_by_id IS NOT NULL;

CREATE TABLE cycle_completions (
  id uuid NOT NULL,
  workspace_id uuid NOT NULL,
  created_at timestamptz NOT NULL DEFAULT now(),
  updated_at timestamptz NOT NULL DEFAULT now(),
  cycle_id uuid NOT NULL,
  mode text NOT NULL CHECK (mode IN ('manual', 'auto')),
  completed_by_id uuid,
  summary jsonb NOT NULL,
  target_cycle_id uuid,
  undo_until timestamptz NOT NULL,
  undone_at timestamptz,
  undone_by_id uuid,
  PRIMARY KEY (id),
  UNIQUE (workspace_id, id),
  FOREIGN KEY (workspace_id) REFERENCES workspaces (id) ON DELETE CASCADE,
  CONSTRAINT fk_cycle_completions_cycle_id FOREIGN KEY (workspace_id, cycle_id) REFERENCES cycles (workspace_id, id),
  CONSTRAINT fk_cycle_completions_target_cycle_id FOREIGN KEY (workspace_id, target_cycle_id) REFERENCES cycles (workspace_id, id),
  CONSTRAINT fk_cycle_completions_completed_by_id FOREIGN KEY (workspace_id, completed_by_id) REFERENCES workspace_members (workspace_id, user_id),
  CONSTRAINT fk_cycle_completions_undone_by_id FOREIGN KEY (workspace_id, undone_by_id) REFERENCES workspace_members (workspace_id, user_id)
);

CREATE TRIGGER touch_updated_at BEFORE UPDATE ON cycle_completions FOR EACH ROW EXECUTE FUNCTION set_updated_at();

CREATE INDEX ix_cycle_completions_cycle ON cycle_completions (workspace_id, cycle_id, created_at DESC);
CREATE INDEX ix_cycle_completions_undo ON cycle_completions (workspace_id, undo_until) WHERE undone_at IS NULL;
CREATE INDEX ix_cycle_completions_target_cycle_id ON cycle_completions (workspace_id, target_cycle_id) WHERE target_cycle_id IS NOT NULL;
CREATE INDEX ix_cycle_completions_completed_by_id ON cycle_completions (workspace_id, completed_by_id) WHERE completed_by_id IS NOT NULL;
CREATE INDEX ix_cycle_completions_undone_by_id ON cycle_completions (workspace_id, undone_by_id) WHERE undone_by_id IS NOT NULL;

CREATE TABLE cycle_completion_items (
  id uuid NOT NULL DEFAULT gen_random_uuid(),
  workspace_id uuid NOT NULL,
  completion_id uuid NOT NULL,
  issue_id uuid NOT NULL,
  action text NOT NULL CHECK (action IN ('rollover', 'backlog', 'keep', 'done')),
  from_cycle_id uuid NOT NULL,
  to_cycle_id uuid,
  prev_status_id uuid,
  created_at timestamptz NOT NULL DEFAULT now(),
  UNIQUE (workspace_id, id),
  FOREIGN KEY (workspace_id) REFERENCES workspaces (id) ON DELETE CASCADE,
  PRIMARY KEY (completion_id, issue_id),
  CONSTRAINT fk_cycle_completion_items_completion_id FOREIGN KEY (workspace_id, completion_id) REFERENCES cycle_completions (workspace_id, id) ON DELETE CASCADE,
  CONSTRAINT fk_cycle_completion_items_issue_id FOREIGN KEY (workspace_id, issue_id) REFERENCES issues (workspace_id, id) ON DELETE CASCADE,
  CONSTRAINT fk_cycle_completion_items_from_cycle_id FOREIGN KEY (workspace_id, from_cycle_id) REFERENCES cycles (workspace_id, id),
  CONSTRAINT fk_cycle_completion_items_to_cycle_id FOREIGN KEY (workspace_id, to_cycle_id) REFERENCES cycles (workspace_id, id)
);

CREATE INDEX ix_cycle_completion_items_issue ON cycle_completion_items (workspace_id, issue_id);
CREATE INDEX ix_cycle_completion_items_to_cycle ON cycle_completion_items (workspace_id, to_cycle_id);
CREATE INDEX ix_cycle_completion_items_from_cycle_id ON cycle_completion_items (workspace_id, from_cycle_id);
CREATE INDEX ix_cycle_completion_items_prev_status_id ON cycle_completion_items (workspace_id, prev_status_id) WHERE prev_status_id IS NOT NULL;

ALTER TABLE cycles ENABLE ROW LEVEL SECURITY;
ALTER TABLE cycles FORCE ROW LEVEL SECURITY;
CREATE POLICY ws_isolation ON cycles USING (workspace_id = nullif(current_setting('app.workspace_id', true), '')::uuid) WITH CHECK (workspace_id = nullif(current_setting('app.workspace_id', true), '')::uuid);

ALTER TABLE cycle_snapshots ENABLE ROW LEVEL SECURITY;
ALTER TABLE cycle_snapshots FORCE ROW LEVEL SECURITY;
CREATE POLICY ws_isolation ON cycle_snapshots USING (workspace_id = nullif(current_setting('app.workspace_id', true), '')::uuid) WITH CHECK (workspace_id = nullif(current_setting('app.workspace_id', true), '')::uuid);

ALTER TABLE member_capacity ENABLE ROW LEVEL SECURITY;
ALTER TABLE member_capacity FORCE ROW LEVEL SECURITY;
CREATE POLICY ws_isolation ON member_capacity USING (workspace_id = nullif(current_setting('app.workspace_id', true), '')::uuid) WITH CHECK (workspace_id = nullif(current_setting('app.workspace_id', true), '')::uuid);

ALTER TABLE cycle_completions ENABLE ROW LEVEL SECURITY;
ALTER TABLE cycle_completions FORCE ROW LEVEL SECURITY;
CREATE POLICY ws_isolation ON cycle_completions USING (workspace_id = nullif(current_setting('app.workspace_id', true), '')::uuid) WITH CHECK (workspace_id = nullif(current_setting('app.workspace_id', true), '')::uuid);

ALTER TABLE cycle_completion_items ENABLE ROW LEVEL SECURITY;
ALTER TABLE cycle_completion_items FORCE ROW LEVEL SECURITY;
CREATE POLICY ws_isolation ON cycle_completion_items USING (workspace_id = nullif(current_setting('app.workspace_id', true), '')::uuid) WITH CHECK (workspace_id = nullif(current_setting('app.workspace_id', true), '')::uuid);

REVOKE ALL ON cycles, cycle_snapshots, member_capacity, cycle_completions, cycle_completion_items FROM PUBLIC;

GRANT SELECT, INSERT, UPDATE, DELETE ON cycles, cycle_snapshots, member_capacity, cycle_completions, cycle_completion_items TO draqen_app;
