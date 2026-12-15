-- +module: kb
-- +phase: expand
-- Owner: F13 module (kb), unit F13-KB-01 (data-model 04 14.12 and 14.13, F13 R-3 and R-4). kb_slug_redirects: old URL path to the current target (article or category), primary key
-- (workspace_id, language, old_path), target_id polymorphic and without a foreign key (a dangling row answers 404), RLS ENABLE, FORCE and ws_isolation, draqen_app SELECT, INSERT, UPDATE and DELETE.
-- It also has an id uuid column only because the tenant-unique lint requires UNIQUE (workspace_id, id) (data-model 14.12 says "std without id": OWNER note).
-- kb_event_buffer: UNLOGGED drain buffer of the stats job (bigserial key, the one deliberate non-uuid key, never referenced or synced), kind and channel checks, index (created_at) for the drain and the
-- 2 day purge, RLS ENABLE, FORCE and ws_isolation (the drain sets the workspace per batch). draqen_app gets nothing: the writers are the definer helpers and kb_public_record_event (not built yet) and
-- the drain reads and deletes as draqen_rollup, the role that already writes kb_article_stats_daily (the data model names draqen_system: OWNER decision). draqen_public gets no table privilege.
-- +goose Up
CREATE TABLE kb_slug_redirects (
  id uuid NOT NULL DEFAULT gen_random_uuid(),
  workspace_id uuid NOT NULL,
  language text NOT NULL,
  old_path text NOT NULL,
  target_type text NOT NULL CHECK (target_type IN ('article', 'category')),
  target_id uuid NOT NULL,
  created_at timestamptz NOT NULL DEFAULT now(),
  UNIQUE (workspace_id, id),
  PRIMARY KEY (workspace_id, language, old_path),
  FOREIGN KEY (workspace_id) REFERENCES workspaces (id) ON DELETE CASCADE
);
CREATE INDEX ix_kb_slug_redirects_target ON kb_slug_redirects (workspace_id, target_type, target_id);

CREATE TABLE kb_event_buffer (
  id bigserial NOT NULL,
  workspace_id uuid NOT NULL,
  article_id uuid NOT NULL,
  kind text NOT NULL CHECK (kind IN ('view', 'helpful_yes', 'helpful_no', 'search_click', 'deflected', 'inserted', 'helpful_yes_undo', 'helpful_no_undo')),
  channel text NOT NULL CHECK (channel IN ('public', 'customer', 'agent')),
  language text,
  session_hash bytea,
  created_at timestamptz NOT NULL DEFAULT now(),
  UNIQUE (workspace_id, id),
  PRIMARY KEY (id)
);
ALTER TABLE kb_event_buffer SET UNLOGGED;
CREATE INDEX ix_kb_event_buffer_created ON kb_event_buffer (created_at);

ALTER TABLE kb_slug_redirects ENABLE ROW LEVEL SECURITY;
ALTER TABLE kb_slug_redirects FORCE ROW LEVEL SECURITY;
CREATE POLICY ws_isolation ON kb_slug_redirects USING (workspace_id = nullif(current_setting('app.workspace_id', true), '')::uuid) WITH CHECK (workspace_id = nullif(current_setting('app.workspace_id', true), '')::uuid);
ALTER TABLE kb_event_buffer ENABLE ROW LEVEL SECURITY;
ALTER TABLE kb_event_buffer FORCE ROW LEVEL SECURITY;
CREATE POLICY ws_isolation ON kb_event_buffer USING (workspace_id = nullif(current_setting('app.workspace_id', true), '')::uuid) WITH CHECK (workspace_id = nullif(current_setting('app.workspace_id', true), '')::uuid);

REVOKE ALL ON kb_slug_redirects, kb_event_buffer FROM PUBLIC;
GRANT SELECT, INSERT, UPDATE, DELETE ON kb_slug_redirects TO draqen_app;
GRANT SELECT, DELETE ON kb_event_buffer TO draqen_rollup;
