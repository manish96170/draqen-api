-- +module: views
-- +phase: expand
-- Owner: F08 module (views), written by F10 (F10-92, data-model 04 section 19 step 21 (041b), 9.9). saved_view_user_state: the personal display override and collapsed groups of one
-- user on one saved view (F08 R-F08-1). Natural key (workspace_id, saved_view_id, user_id) as documented, plus id with a gen_random_uuid() default for the tenant key.
-- Grants (draqen_app only): SELECT, INSERT, UPDATE and DELETE. RLS: ENABLE, FORCE and ws_isolation.
-- +goose Up
CREATE TABLE saved_view_user_state (
  id uuid NOT NULL DEFAULT gen_random_uuid(),
  workspace_id uuid NOT NULL,
  saved_view_id uuid NOT NULL,
  user_id uuid NOT NULL,
  display jsonb NOT NULL,
  display_schema_version smallint NOT NULL DEFAULT 1,
  collapsed_groups jsonb NOT NULL DEFAULT '[]',
  version int NOT NULL DEFAULT 1,
  created_at timestamptz NOT NULL DEFAULT now(),
  updated_at timestamptz NOT NULL DEFAULT now(),
  UNIQUE (workspace_id, id),
  FOREIGN KEY (workspace_id) REFERENCES workspaces (id) ON DELETE CASCADE,
  PRIMARY KEY (workspace_id, saved_view_id, user_id),
  CONSTRAINT fk_saved_view_user_state_saved_view_id FOREIGN KEY (workspace_id, saved_view_id) REFERENCES saved_views (workspace_id, id) ON DELETE CASCADE,
  CONSTRAINT fk_saved_view_user_state_user_id FOREIGN KEY (workspace_id, user_id) REFERENCES workspace_members (workspace_id, user_id)
);

CREATE TRIGGER touch_updated_at BEFORE UPDATE ON saved_view_user_state FOR EACH ROW EXECUTE FUNCTION set_updated_at();

CREATE INDEX ix_saved_view_user_state_user ON saved_view_user_state (workspace_id, user_id);

ALTER TABLE saved_view_user_state ENABLE ROW LEVEL SECURITY;
ALTER TABLE saved_view_user_state FORCE ROW LEVEL SECURITY;
CREATE POLICY ws_isolation ON saved_view_user_state USING (workspace_id = nullif(current_setting('app.workspace_id', true), '')::uuid) WITH CHECK (workspace_id = nullif(current_setting('app.workspace_id', true), '')::uuid);

REVOKE ALL ON saved_view_user_state FROM PUBLIC;

GRANT SELECT, INSERT, UPDATE, DELETE ON saved_view_user_state TO draqen_app;
