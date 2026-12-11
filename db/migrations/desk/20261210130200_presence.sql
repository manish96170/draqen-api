-- +module: desk
-- +phase: expand
-- Owner: F16 module (desk) (F14-44, data-model 05 section 13 step 10)
-- presence (6.8): UNLOGGED, a 30 second heartbeat (D-sd-6). The key is (workspace_id, issue_id, user_id) as documented; the row follows its issue (ON DELETE CASCADE).
-- Grants (draqen_app only): SELECT, INSERT, UPDATE and DELETE (the heartbeat upsert and the sweep).
-- +goose Up
CREATE TABLE presence (
  id uuid NOT NULL DEFAULT gen_random_uuid(),
  workspace_id uuid NOT NULL,
  issue_id uuid NOT NULL,
  user_id uuid NOT NULL,
  state text NOT NULL DEFAULT 'viewing',
  composing_visibility text,
  client_id text NOT NULL,
  heartbeat_at timestamptz NOT NULL DEFAULT now(),
  expires_at timestamptz NOT NULL DEFAULT now() + interval '30 seconds',
  created_at timestamptz NOT NULL DEFAULT now(),
  updated_at timestamptz NOT NULL DEFAULT now(),
  PRIMARY KEY (workspace_id, issue_id, user_id),
  UNIQUE (workspace_id, id),
  FOREIGN KEY (workspace_id) REFERENCES workspaces (id) ON DELETE CASCADE,
  CHECK (state IN ('viewing', 'composing')),
  CHECK (composing_visibility IN ('external', 'internal')),
  CHECK (char_length(client_id) BETWEEN 1 AND 64),
  CONSTRAINT fk_presence_issue_id FOREIGN KEY (workspace_id, issue_id) REFERENCES issues (workspace_id, id) ON DELETE CASCADE,
  CONSTRAINT fk_presence_user_id FOREIGN KEY (user_id) REFERENCES users (id)
);
ALTER TABLE presence SET UNLOGGED;
CREATE INDEX ix_presence_expires_at ON presence (expires_at);
CREATE TRIGGER touch_updated_at BEFORE UPDATE ON presence FOR EACH ROW EXECUTE FUNCTION set_updated_at();

REVOKE ALL ON presence FROM PUBLIC;
GRANT SELECT, INSERT, UPDATE, DELETE ON presence TO draqen_app;
