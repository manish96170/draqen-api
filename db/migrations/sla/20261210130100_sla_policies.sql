-- +module: sla
-- +phase: expand
-- Owner: F15 module (sla), written by F14 (F14-44, data-model 05 section 13 step 2)
-- sla_policies (4.6), sla_policy_versions (4.7), sla_targets (4.8), sla_applicability_rules (4.9), sla_pause_rules (4.10) and sla_escalation_steps (4.11). A policy header points at its current
-- version and a version points at its policy, so sla_policies.current_version_id is added after both tables exist, DEFERRABLE INITIALLY DEFERRED, NOT VALID then VALIDATE.
-- sla_pause_rules.status_id has no foreign key: statuses belongs to the workflow module (F06-01), which is not merged; the constraint is an OPEN item of the PR.
-- Versions are append-only for draqen_app (SELECT, INSERT; the immutability triggers are in the triggers file); children of a version follow it (ON DELETE CASCADE).
-- Grants (draqen_app only): SELECT, INSERT, UPDATE and DELETE on sla_applicability_rules and sla_pause_rules; sla_policies SELECT, INSERT, UPDATE (archived, never deleted by the app; a deleted team removes its policies, ON DELETE CASCADE); sla_policy_versions, sla_targets and sla_escalation_steps SELECT, INSERT (a version and its children are never edited, 4.7).
-- +goose Up
CREATE TABLE sla_policies (
  id uuid NOT NULL,
  workspace_id uuid NOT NULL,
  team_id uuid,
  name text NOT NULL,
  description text,
  is_enabled boolean NOT NULL DEFAULT true,
  is_default boolean NOT NULL DEFAULT false,
  current_version_id uuid,
  version int NOT NULL DEFAULT 1,
  archived_at timestamptz,
  created_at timestamptz NOT NULL DEFAULT now(),
  updated_at timestamptz NOT NULL DEFAULT now(),
  PRIMARY KEY (id),
  UNIQUE (workspace_id, id),
  FOREIGN KEY (workspace_id) REFERENCES workspaces (id) ON DELETE CASCADE,
  CHECK (char_length(name) BETWEEN 1 AND 120),
  CHECK (version >= 1),
  CONSTRAINT fk_sla_policies_team_id FOREIGN KEY (workspace_id, team_id) REFERENCES teams (workspace_id, id) ON DELETE CASCADE
);
CREATE INDEX ix_sla_policies_team_id ON sla_policies (workspace_id, team_id) WHERE archived_at is null and is_enabled;
CREATE INDEX ix_sla_policies_current_version_id ON sla_policies (workspace_id, current_version_id) WHERE current_version_id IS NOT NULL;
CREATE UNIQUE INDEX ux_sla_policies_default ON sla_policies (workspace_id, team_id) NULLS NOT DISTINCT WHERE is_default AND archived_at IS NULL;
CREATE UNIQUE INDEX ux_sla_policies_name ON sla_policies (workspace_id, team_id, lower(name)) NULLS NOT DISTINCT WHERE archived_at IS NULL;
CREATE TRIGGER touch_updated_at BEFORE UPDATE ON sla_policies FOR EACH ROW EXECUTE FUNCTION set_updated_at();

CREATE TABLE sla_policy_versions (
  id uuid NOT NULL,
  workspace_id uuid NOT NULL,
  policy_id uuid NOT NULL,
  version int NOT NULL,
  reopen_behavior text NOT NULL DEFAULT 'resume',
  skip_first_response_if_staff_created boolean NOT NULL DEFAULT true,
  count_automated_replies boolean NOT NULL DEFAULT false,
  escalate_when_paused boolean NOT NULL DEFAULT false,
  change_note text,
  created_by_id uuid NOT NULL,
  created_at timestamptz NOT NULL DEFAULT now(),
  updated_at timestamptz NOT NULL DEFAULT now(),
  PRIMARY KEY (id),
  UNIQUE (workspace_id, id),
  FOREIGN KEY (workspace_id) REFERENCES workspaces (id) ON DELETE CASCADE,
  CHECK (version >= 1),
  CHECK (reopen_behavior IN ('resume', 'restart')),
  CONSTRAINT fk_sla_policy_versions_policy_id FOREIGN KEY (workspace_id, policy_id) REFERENCES sla_policies (workspace_id, id) ON DELETE CASCADE,
  CONSTRAINT fk_sla_policy_versions_created_by_id FOREIGN KEY (created_by_id) REFERENCES users (id)
);
CREATE INDEX ix_sla_policy_versions_policy_id ON sla_policy_versions (workspace_id, policy_id);
CREATE UNIQUE INDEX ux_sla_policy_versions_version ON sla_policy_versions (policy_id, version);

CREATE TABLE sla_targets (
  id uuid NOT NULL,
  workspace_id uuid NOT NULL,
  policy_version_id uuid NOT NULL,
  priority smallint NOT NULL,
  issue_type_id uuid,
  triage_s int,
  triage_mode text NOT NULL DEFAULT 'business',
  first_response_s int,
  first_response_mode text NOT NULL DEFAULT 'business',
  resolution_s int,
  resolution_mode text NOT NULL DEFAULT 'business',
  created_at timestamptz NOT NULL DEFAULT now(),
  updated_at timestamptz NOT NULL DEFAULT now(),
  PRIMARY KEY (id),
  UNIQUE (workspace_id, id),
  FOREIGN KEY (workspace_id) REFERENCES workspaces (id) ON DELETE CASCADE,
  CHECK (priority BETWEEN 0 AND 4),
  CHECK (triage_s > 0),
  CHECK (first_response_s > 0),
  CHECK (resolution_s > 0),
  CHECK (triage_mode IN ('business', 'calendar')),
  CHECK (first_response_mode IN ('business', 'calendar')),
  CHECK (resolution_mode IN ('business', 'calendar')),
  CHECK (triage_s IS NOT NULL OR first_response_s IS NOT NULL OR resolution_s IS NOT NULL),
  CONSTRAINT fk_sla_targets_issue_type_id FOREIGN KEY (workspace_id, issue_type_id) REFERENCES issue_types (workspace_id, id) ON DELETE CASCADE,
  CONSTRAINT fk_sla_targets_policy_version_id FOREIGN KEY (workspace_id, policy_version_id) REFERENCES sla_policy_versions (workspace_id, id) ON DELETE CASCADE
);
CREATE INDEX ix_sla_targets_issue_type_id ON sla_targets (workspace_id, issue_type_id) WHERE issue_type_id IS NOT NULL;
CREATE UNIQUE INDEX ux_sla_targets_key ON sla_targets (policy_version_id, priority, issue_type_id) NULLS NOT DISTINCT;

CREATE TABLE sla_applicability_rules (
  id uuid NOT NULL,
  workspace_id uuid NOT NULL,
  team_id uuid,
  sort_key text COLLATE "C" NOT NULL,
  name text NOT NULL,
  filter jsonb NOT NULL,
  policy_id uuid NOT NULL,
  is_enabled boolean NOT NULL DEFAULT true,
  created_at timestamptz NOT NULL DEFAULT now(),
  updated_at timestamptz NOT NULL DEFAULT now(),
  PRIMARY KEY (id),
  UNIQUE (workspace_id, id),
  FOREIGN KEY (workspace_id) REFERENCES workspaces (id) ON DELETE CASCADE,
  CHECK (jsonb_typeof(filter) = 'object'),
  CONSTRAINT fk_sla_applicability_rules_policy_id FOREIGN KEY (workspace_id, policy_id) REFERENCES sla_policies (workspace_id, id) ON DELETE CASCADE,
  CONSTRAINT fk_sla_applicability_rules_team_id FOREIGN KEY (workspace_id, team_id) REFERENCES teams (workspace_id, id)
);
CREATE INDEX ix_sla_applicability_rules_team_id_sort_key ON sla_applicability_rules (workspace_id, team_id, sort_key) WHERE is_enabled;
CREATE INDEX ix_sla_applicability_rules_policy_id ON sla_applicability_rules (workspace_id, policy_id);
CREATE TRIGGER touch_updated_at BEFORE UPDATE ON sla_applicability_rules FOR EACH ROW EXECUTE FUNCTION set_updated_at();

CREATE TABLE sla_pause_rules (
  id uuid NOT NULL,
  workspace_id uuid NOT NULL,
  scope text NOT NULL DEFAULT 'policy_version',
  policy_version_id uuid,
  kind text NOT NULL,
  status_id uuid,
  filter jsonb,
  applies_to text NOT NULL DEFAULT 'resolution',
  reason_key text NOT NULL,
  reason_label text,
  position smallint NOT NULL DEFAULT 0,
  is_enabled boolean NOT NULL DEFAULT true,
  source text NOT NULL DEFAULT 'policy',
  created_at timestamptz NOT NULL DEFAULT now(),
  updated_at timestamptz NOT NULL DEFAULT now(),
  PRIMARY KEY (id),
  UNIQUE (workspace_id, id),
  FOREIGN KEY (workspace_id) REFERENCES workspaces (id) ON DELETE CASCADE,
  CHECK (scope IN ('workspace', 'policy_version')),
  CHECK (kind IN ('status', 'filter')),
  CHECK (applies_to IN ('all', 'first_response', 'resolution', 'triage')),
  CHECK (reason_key IN ('waiting_on_customer', 'waiting_on_third_party', 'custom')),
  CHECK (source IN ('workflow_editor', 'blueprint', 'policy')),
  CHECK ((scope = 'policy_version') = (policy_version_id IS NOT NULL)),
  CHECK (((kind = 'status') = (status_id IS NOT NULL)) AND ((kind = 'filter') = (filter IS NOT NULL))),
  CHECK (scope = 'policy_version' OR kind = 'status'),
  CONSTRAINT fk_sla_pause_rules_policy_version_id FOREIGN KEY (workspace_id, policy_version_id) REFERENCES sla_policy_versions (workspace_id, id) ON DELETE CASCADE
);
CREATE INDEX ix_sla_pause_rules_policy_version_id ON sla_pause_rules (policy_version_id) WHERE scope='policy_version';
CREATE INDEX ix_sla_pause_rules_status_id ON sla_pause_rules (workspace_id, status_id) WHERE scope='workspace' and is_enabled;
CREATE UNIQUE INDEX ux_sla_pause_rules_status ON sla_pause_rules (workspace_id, status_id, applies_to) WHERE scope = 'workspace';
CREATE TRIGGER touch_updated_at BEFORE UPDATE ON sla_pause_rules FOR EACH ROW EXECUTE FUNCTION set_updated_at();

CREATE TABLE sla_escalation_steps (
  id uuid NOT NULL,
  workspace_id uuid NOT NULL,
  policy_version_id uuid NOT NULL,
  metric text NOT NULL,
  trigger_kind text NOT NULL,
  percent smallint,
  offset_s int,
  webhook_event text,
  actions jsonb NOT NULL DEFAULT '[]',
  position smallint NOT NULL DEFAULT 0,
  created_at timestamptz NOT NULL DEFAULT now(),
  updated_at timestamptz NOT NULL DEFAULT now(),
  PRIMARY KEY (id),
  UNIQUE (workspace_id, id),
  FOREIGN KEY (workspace_id) REFERENCES workspaces (id) ON DELETE CASCADE,
  CHECK (metric IN ('first_response', 'resolution', 'triage')),
  CHECK (trigger_kind IN ('percent', 'after_breach')),
  CHECK (percent BETWEEN 1 AND 99),
  CHECK (offset_s > 0),
  CHECK (webhook_event IN ('high_risk')),
  CHECK (jsonb_typeof(actions) = 'array'),
  CHECK (((trigger_kind = 'percent') = (percent IS NOT NULL)) AND ((trigger_kind = 'after_breach') = (offset_s IS NOT NULL))),
  CONSTRAINT fk_sla_escalation_steps_policy_version_id FOREIGN KEY (workspace_id, policy_version_id) REFERENCES sla_policy_versions (workspace_id, id) ON DELETE CASCADE
);
CREATE INDEX ix_sla_escalation_steps_policy_version_id_metric_position ON sla_escalation_steps (policy_version_id, metric, position);
CREATE UNIQUE INDEX ux_sla_escalation_steps_key ON sla_escalation_steps (policy_version_id, metric, trigger_kind, percent, offset_s) NULLS NOT DISTINCT;

ALTER TABLE sla_policies ADD CONSTRAINT fk_sla_policies_current_version_id FOREIGN KEY (workspace_id, current_version_id) REFERENCES sla_policy_versions (workspace_id, id) DEFERRABLE INITIALLY DEFERRED NOT VALID;
ALTER TABLE sla_policies VALIDATE CONSTRAINT fk_sla_policies_current_version_id;

REVOKE ALL ON sla_policies, sla_policy_versions, sla_targets, sla_applicability_rules, sla_pause_rules, sla_escalation_steps FROM PUBLIC;
GRANT SELECT, INSERT, UPDATE ON sla_policies TO draqen_app;
GRANT SELECT, INSERT ON sla_policy_versions, sla_targets, sla_escalation_steps TO draqen_app;
GRANT SELECT, INSERT, UPDATE, DELETE ON sla_applicability_rules, sla_pause_rules TO draqen_app;
REVOKE DELETE ON sla_policies FROM draqen_app;
REVOKE UPDATE, DELETE ON sla_policy_versions, sla_targets, sla_escalation_steps FROM draqen_app;
