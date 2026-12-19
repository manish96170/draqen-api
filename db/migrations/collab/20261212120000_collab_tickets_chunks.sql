-- +module: collab
-- +phase: expand
-- Owner: F12 module (collab), unit F12-U01 (R-F12-3 and R-F12-4, data-model 04 sections 13.10 and 13.11). Two UNLOGGED tables. collab_tickets_used (jti text PRIMARY KEY, expires_at timestamptz NOT NULL,
-- index on expires_at) is the replay guard of the 30 second collab ticket: INSERT ... ON CONFLICT DO NOTHING RETURNING enforces single use, the sweeper purges expired rows. It has no workspace_id and no
-- RLS by design (13.10: the JWT id is a random 128-bit value). Because it is tenantless, no runtime role is granted anything here: the spec names a "collab function role" that does not exist yet (owner
-- question in the F12-U01 handoff), so the table is revoked from PUBLIC and the grant follows once the role is decided. collab_chunks is the reassembly buffer for client updates over 18 KB: primary key
-- (document_id, msg_id, idx), id (gen_random_uuid() default) for the tenant key, composite foreign key to documents ON DELETE CASCADE, foreign key (workspace_id, user_id) to workspace_members,
-- index on expires_at (60 second expiry, swept). RLS: ENABLE, FORCE and ws_isolation. Grants: draqen_app SELECT, INSERT and DELETE (chunks are never updated).
-- +goose Up
CREATE TABLE collab_tickets_used (
  jti text NOT NULL,
  expires_at timestamptz NOT NULL,
  PRIMARY KEY (jti)
);
CREATE INDEX ix_collab_tickets_used_expires ON collab_tickets_used (expires_at);
ALTER TABLE collab_tickets_used SET UNLOGGED;

CREATE TABLE collab_chunks (
  id uuid NOT NULL DEFAULT gen_random_uuid(),
  workspace_id uuid NOT NULL,
  document_id uuid NOT NULL,
  msg_id text NOT NULL,
  idx smallint NOT NULL,
  total smallint NOT NULL,
  user_id uuid NOT NULL,
  data bytea NOT NULL,
  expires_at timestamptz NOT NULL,
  PRIMARY KEY (document_id, msg_id, idx),
  UNIQUE (workspace_id, id),
  FOREIGN KEY (workspace_id) REFERENCES workspaces (id) ON DELETE CASCADE,
  CONSTRAINT fk_collab_chunks_document_id FOREIGN KEY (workspace_id, document_id) REFERENCES documents (workspace_id, id) ON DELETE CASCADE,
  CONSTRAINT fk_collab_chunks_user_id FOREIGN KEY (workspace_id, user_id) REFERENCES workspace_members (workspace_id, user_id)
);
CREATE INDEX ix_collab_chunks_expires ON collab_chunks (expires_at);
ALTER TABLE collab_chunks SET UNLOGGED;

ALTER TABLE collab_chunks ENABLE ROW LEVEL SECURITY;
ALTER TABLE collab_chunks FORCE ROW LEVEL SECURITY;
CREATE POLICY ws_isolation ON collab_chunks USING (workspace_id = nullif(current_setting('app.workspace_id', true), '')::uuid) WITH CHECK (workspace_id = nullif(current_setting('app.workspace_id', true), '')::uuid);

REVOKE ALL ON collab_tickets_used, collab_chunks FROM PUBLIC;

GRANT SELECT, INSERT, DELETE ON collab_chunks TO draqen_app;
