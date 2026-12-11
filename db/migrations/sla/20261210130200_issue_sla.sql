-- +module: sla
-- +phase: expand
-- Owner: F15 module (sla), written by F14 (F14-44, data-model 05 section 13 step 6)
-- issue_sla (4.12), issue_sla_pauses (4.13) and sla_overrides (4.14). issue_sla is not partitioned (the data model sizes it at 2 to 3 million rows with a small hot partial index). A timer and its
-- children follow the issue (ON DELETE CASCADE). issue_sla_pauses.status_id has no foreign key (statuses, F06-01, not merged); issue_sla_pauses.rule_id has none by design (4.13).
-- is_cancelled is a plain column with default false (owner answer D-F15-1, migration 20).
-- Grants (draqen_app only): issue_sla SELECT, INSERT, UPDATE, DELETE; issue_sla_pauses SELECT, INSERT, UPDATE (history, no DELETE); sla_overrides SELECT, INSERT (immutable audit rows).
-- +goose Up
CREATE TABLE issue_sla (
  id uuid NOT NULL,
  workspace_id uuid NOT NULL,
  issue_id uuid NOT NULL,
  metric text NOT NULL,
  policy_id uuid NOT NULL,
  policy_version_id uuid NOT NULL,
  calendar_id uuid NOT NULL,
  calendar_version int NOT NULL,
  time_mode text NOT NULL,
  target_s int NOT NULL,
  extension_s int NOT NULL DEFAULT 0,
  started_at timestamptz NOT NULL,
  paused_since timestamptz,
  paused_total_s int NOT NULL DEFAULT 0,
  due_at timestamptz,
  state text NOT NULL DEFAULT 'running',
  breached_at timestamptz,
  stopped_at timestamptz,
  elapsed_s int,
  next_check_at timestamptz,
  fired_step_ids uuid[] NOT NULL DEFAULT '{}',
  epoch int NOT NULL DEFAULT 1,
  recomputed_at timestamptz NOT NULL DEFAULT now(),
  version int NOT NULL DEFAULT 1,
  stop_reason text,
  created_at timestamptz NOT NULL DEFAULT now(),
  updated_at timestamptz NOT NULL DEFAULT now(),
  is_cancelled boolean NOT NULL DEFAULT false,
  PRIMARY KEY (id),
  UNIQUE (workspace_id, id),
  FOREIGN KEY (workspace_id) REFERENCES workspaces (id) ON DELETE CASCADE,
  CHECK (metric IN ('first_response', 'resolution', 'triage')),
  CHECK (time_mode IN ('business', 'calendar')),
  CHECK (target_s > 0),
  CHECK (target_s + extension_s > 0),
  CHECK (state IN ('running', 'paused', 'met', 'stopped')),
  CHECK (stop_reason IN ('first_reply', 'completed', 'triage_accepted', 'triage_left', 'canceled', 'deleted', 'override', 'policy_detached', 'triage_declined')),
  CHECK (state <> 'paused' OR paused_since IS NOT NULL),
  CHECK (state IN ('met', 'stopped') OR stopped_at IS NULL),
  CHECK (next_check_at IS NULL OR state = 'running'),
  CHECK (paused_total_s >= 0),
  CHECK (epoch >= 1),
  CHECK (version >= 1),
  CONSTRAINT fk_issue_sla_calendar_id FOREIGN KEY (workspace_id, calendar_id) REFERENCES calendars (workspace_id, id),
  CONSTRAINT fk_issue_sla_issue_id FOREIGN KEY (workspace_id, issue_id) REFERENCES issues (workspace_id, id) ON DELETE CASCADE,
  CONSTRAINT fk_issue_sla_policy_id FOREIGN KEY (workspace_id, policy_id) REFERENCES sla_policies (workspace_id, id),
  CONSTRAINT fk_issue_sla_policy_version_id FOREIGN KEY (workspace_id, policy_version_id) REFERENCES sla_policy_versions (workspace_id, id)
);
CREATE INDEX ix_issue_sla_next_check_at ON issue_sla (next_check_at) WHERE next_check_at is not null;
CREATE INDEX ix_issue_sla_due_at ON issue_sla (workspace_id, due_at) WHERE state = 'running';
CREATE INDEX ix_issue_sla_policy_version_id ON issue_sla (workspace_id, policy_version_id) WHERE state in ('running','paused');
CREATE INDEX ix_issue_sla_breached_at ON issue_sla (workspace_id, breached_at) WHERE breached_at is not null;
CREATE INDEX ix_issue_sla_calendar_id ON issue_sla (workspace_id, calendar_id) WHERE state in ('running','paused');
CREATE INDEX ix_issue_sla_started_at ON issue_sla (workspace_id, started_at);
CREATE INDEX ix_issue_sla_stopped_at ON issue_sla (workspace_id, stopped_at) WHERE stopped_at is not null;
CREATE INDEX ix_issue_sla_policy_id ON issue_sla (workspace_id, policy_id);
CREATE UNIQUE INDEX ux_issue_sla_metric ON issue_sla (issue_id, metric);
CREATE TRIGGER touch_updated_at BEFORE UPDATE ON issue_sla FOR EACH ROW EXECUTE FUNCTION set_updated_at();

CREATE TABLE issue_sla_pauses (
  id uuid NOT NULL,
  workspace_id uuid NOT NULL,
  issue_sla_id uuid NOT NULL,
  issue_id uuid NOT NULL,
  paused_at timestamptz NOT NULL,
  resumed_at timestamptz,
  reason_key text NOT NULL,
  counted boolean NOT NULL DEFAULT true,
  rule_id uuid,
  status_id uuid,
  work_s int,
  created_at timestamptz NOT NULL DEFAULT now(),
  updated_at timestamptz NOT NULL DEFAULT now(),
  PRIMARY KEY (id),
  UNIQUE (workspace_id, id),
  FOREIGN KEY (workspace_id) REFERENCES workspaces (id) ON DELETE CASCADE,
  CHECK (reason_key IN ('waiting_on_customer', 'waiting_on_third_party', 'custom', 'manual', 'resolved', 'detached')),
  CHECK (resumed_at IS NULL OR resumed_at >= paused_at),
  CONSTRAINT fk_issue_sla_pauses_issue_id FOREIGN KEY (workspace_id, issue_id) REFERENCES issues (workspace_id, id) ON DELETE CASCADE,
  CONSTRAINT fk_issue_sla_pauses_issue_sla_id FOREIGN KEY (workspace_id, issue_sla_id) REFERENCES issue_sla (workspace_id, id) ON DELETE CASCADE
);
CREATE INDEX ix_issue_sla_pauses_issue_sla_id_paused_at ON issue_sla_pauses (issue_sla_id, paused_at);
CREATE INDEX ix_issue_sla_pauses_reason_key_paused_at ON issue_sla_pauses (workspace_id, reason_key, paused_at);
CREATE INDEX ix_issue_sla_pauses_issue_id ON issue_sla_pauses (workspace_id, issue_id);
CREATE INDEX ix_issue_sla_pauses_status_id ON issue_sla_pauses (workspace_id, status_id) WHERE status_id IS NOT NULL;
CREATE UNIQUE INDEX ux_issue_sla_pauses_open ON issue_sla_pauses (issue_sla_id) WHERE resumed_at IS NULL;
CREATE TRIGGER touch_updated_at BEFORE UPDATE ON issue_sla_pauses FOR EACH ROW EXECUTE FUNCTION set_updated_at();

CREATE TABLE sla_overrides (
  id uuid NOT NULL,
  workspace_id uuid NOT NULL,
  issue_sla_id uuid NOT NULL,
  issue_id uuid NOT NULL,
  action text NOT NULL,
  delta_s int,
  reason text NOT NULL,
  actor_id uuid NOT NULL,
  before jsonb NOT NULL,
  after jsonb NOT NULL,
  created_at timestamptz NOT NULL DEFAULT now(),
  updated_at timestamptz NOT NULL DEFAULT now(),
  PRIMARY KEY (id),
  UNIQUE (workspace_id, id),
  FOREIGN KEY (workspace_id) REFERENCES workspaces (id) ON DELETE CASCADE,
  CHECK (action IN ('extend', 'reduce', 'stop', 'reset', 'resume_stopped')),
  CHECK (delta_s > 0),
  CHECK ((action IN ('extend', 'reduce')) = (delta_s IS NOT NULL)),
  CHECK (char_length(btrim(reason)) BETWEEN 5 AND 1000),
  CHECK (jsonb_typeof(before) = 'object'),
  CHECK (jsonb_typeof(after) = 'object'),
  CONSTRAINT fk_sla_overrides_issue_id FOREIGN KEY (workspace_id, issue_id) REFERENCES issues (workspace_id, id) ON DELETE CASCADE,
  CONSTRAINT fk_sla_overrides_issue_sla_id FOREIGN KEY (workspace_id, issue_sla_id) REFERENCES issue_sla (workspace_id, id) ON DELETE CASCADE,
  CONSTRAINT fk_sla_overrides_actor_id FOREIGN KEY (actor_id) REFERENCES users (id)
);
CREATE INDEX ix_sla_overrides_issue_id_created_at ON sla_overrides (issue_id, created_at desc);
CREATE INDEX ix_sla_overrides_created_at ON sla_overrides (workspace_id, created_at desc);

REVOKE ALL ON issue_sla, issue_sla_pauses, sla_overrides FROM PUBLIC;
GRANT SELECT, INSERT, UPDATE, DELETE ON issue_sla TO draqen_app;
GRANT SELECT, INSERT, UPDATE ON issue_sla_pauses TO draqen_app;
GRANT SELECT, INSERT ON sla_overrides TO draqen_app;
REVOKE DELETE ON issue_sla_pauses FROM draqen_app;
REVOKE UPDATE, DELETE ON sla_overrides FROM draqen_app;
