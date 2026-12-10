-- +module: collab
-- +phase: expand
-- Owner: F12 module (collab), written by F10 (F10-92, data-model 04 section 19 step 15). doc_updates (13.6, the Yjs update log, PARTITION BY RANGE (created_at), monthly), doc_snapshots (13.7),
-- doc_rooms (13.8) and collab_connections (13.9, UNLOGGED). collab_tickets_used, collab_chunks, doc_edit_requests, doc_drafts and doc_draft_deltas are tables of F12-U01, F12-U31 and F12-U40.
-- doc_updates follows rule H of the base migrations note (parent, DEFAULT partition with guards, registry and gate rows; the U67 creator makes the months). Keys: PRIMARY KEY (created_at, id),
-- UNIQUE (workspace_id, id, created_at) and UNIQUE (document_id, seq, created_at) (the partition key is part of every unique key; (document_id, seq) is unique by the allocator). user_id has no
-- foreign key (log rows outlive members). The foreign key to documents is ON DELETE CASCADE: a purged document takes its update log with it (13.1 retention), although the app role cannot delete log rows. doc_snapshots, doc_rooms and collab_connections keep their natural keys and get id (gen_random_uuid() default) for the tenant key.
-- Grants (draqen_app only): doc_updates SELECT and INSERT (append-only; UPDATE and DELETE revoked by name, only the partition job drops a month); doc_snapshots, doc_rooms and collab_connections
-- SELECT, INSERT, UPDATE and DELETE. RLS: ENABLE, FORCE and ws_isolation on all four tables.
-- +goose Up
CREATE TABLE doc_updates (
  id uuid NOT NULL,
  created_at timestamptz NOT NULL DEFAULT now(),
  workspace_id uuid NOT NULL,
  document_id uuid NOT NULL,
  seq bigint NOT NULL,
  update bytea NOT NULL,
  client_id text,
  user_id uuid,
  origin text NOT NULL DEFAULT 'client' CHECK (origin IN ('client', 'server', 'restore', 'import', 'template')),
  size_bytes int NOT NULL,
  PRIMARY KEY (created_at, id),
  UNIQUE (workspace_id, id, created_at),
  UNIQUE (document_id, seq, created_at),
  FOREIGN KEY (workspace_id) REFERENCES workspaces (id) ON DELETE CASCADE,
  CONSTRAINT fk_doc_updates_document_id FOREIGN KEY (workspace_id, document_id) REFERENCES documents (workspace_id, id) ON DELETE CASCADE
) PARTITION BY RANGE (created_at);
CREATE INDEX ix_doc_updates_replay ON doc_updates (workspace_id, document_id, seq);

CREATE TABLE doc_updates_default PARTITION OF doc_updates DEFAULT;
INSERT INTO partition_registry (partition_name, parent_table, class, range_from, range_to) VALUES ('doc_updates_default', 'doc_updates', 'S', '-infinity', 'infinity');
INSERT INTO partition_gate (parent_table, default_rows) VALUES ('doc_updates', 0);
SET LOCAL ROLE draqen_definer;
GRANT EXECUTE ON FUNCTION ops.partition_default_guard() TO SESSION_USER;
RESET ROLE;
CREATE TRIGGER partition_default_count AFTER INSERT OR DELETE ON doc_updates_default FOR EACH ROW EXECUTE FUNCTION ops.partition_default_guard('doc_updates');
CREATE TRIGGER partition_default_truncate AFTER TRUNCATE ON doc_updates_default FOR EACH STATEMENT EXECUTE FUNCTION ops.partition_default_guard('doc_updates');
SET LOCAL ROLE draqen_definer;
REVOKE EXECUTE ON FUNCTION ops.partition_default_guard() FROM SESSION_USER;
RESET ROLE;
ALTER TABLE doc_updates_default ENABLE ROW LEVEL SECURITY;
ALTER TABLE doc_updates_default FORCE ROW LEVEL SECURITY;

CREATE TABLE doc_snapshots (
  id uuid NOT NULL DEFAULT gen_random_uuid(),
  workspace_id uuid NOT NULL,
  document_id uuid NOT NULL,
  seq bigint NOT NULL,
  state bytea NOT NULL,
  state_vector bytea NOT NULL,
  size_bytes int,
  created_at timestamptz NOT NULL DEFAULT now(),
  created_by_type text NOT NULL DEFAULT 'system',
  created_by_id uuid,
  UNIQUE (workspace_id, id),
  FOREIGN KEY (workspace_id) REFERENCES workspaces (id) ON DELETE CASCADE,
  PRIMARY KEY (document_id, seq),
  CONSTRAINT fk_doc_snapshots_document_id FOREIGN KEY (workspace_id, document_id) REFERENCES documents (workspace_id, id)
);

CREATE TABLE doc_rooms (
  id uuid NOT NULL DEFAULT gen_random_uuid(),
  workspace_id uuid NOT NULL,
  document_id uuid NOT NULL,
  connection_count int NOT NULL DEFAULT 0,
  editor_count int NOT NULL DEFAULT 0,
  max_editors int NOT NULL DEFAULT 25,
  opened_at timestamptz NOT NULL DEFAULT now(),
  last_activity_at timestamptz NOT NULL DEFAULT now(),
  state text NOT NULL DEFAULT 'open' CHECK (state IN ('open', 'idle', 'compacting')),
  lease_owner text,
  lease_until timestamptz,
  last_seq_seen bigint NOT NULL DEFAULT 0,
  UNIQUE (workspace_id, id),
  FOREIGN KEY (workspace_id) REFERENCES workspaces (id) ON DELETE CASCADE,
  PRIMARY KEY (document_id),
  CONSTRAINT fk_doc_rooms_document_id FOREIGN KEY (workspace_id, document_id) REFERENCES documents (workspace_id, id) ON DELETE CASCADE
);

CREATE INDEX ix_doc_rooms_idle ON doc_rooms (state, last_activity_at) WHERE connection_count = 0;
CREATE INDEX ix_doc_rooms_workspace ON doc_rooms (workspace_id);

CREATE TABLE collab_connections (
  id uuid NOT NULL DEFAULT gen_random_uuid(),
  workspace_id uuid NOT NULL,
  connection_id text NOT NULL,
  document_id uuid NOT NULL,
  user_id uuid NOT NULL,
  member_type text NOT NULL,
  can_edit boolean NOT NULL,
  display_name text NOT NULL,
  color text NOT NULL,
  endpoint text NOT NULL,
  connected_at timestamptz NOT NULL DEFAULT now(),
  last_seen_at timestamptz NOT NULL DEFAULT now(),
  perm_checked_at timestamptz NOT NULL DEFAULT now(),
  expires_at timestamptz NOT NULL,
  UNIQUE (workspace_id, id),
  FOREIGN KEY (workspace_id) REFERENCES workspaces (id) ON DELETE CASCADE,
  PRIMARY KEY (connection_id),
  CONSTRAINT fk_collab_connections_document_id FOREIGN KEY (workspace_id, document_id) REFERENCES documents (workspace_id, id) ON DELETE CASCADE,
  CONSTRAINT fk_collab_connections_user_id FOREIGN KEY (workspace_id, user_id) REFERENCES workspace_members (workspace_id, user_id)
);

CREATE INDEX ix_collab_connections_fanout ON collab_connections (workspace_id, document_id);
CREATE INDEX ix_collab_connections_expires ON collab_connections (expires_at);
CREATE INDEX ix_collab_connections_user ON collab_connections (workspace_id, user_id);
ALTER TABLE collab_connections SET UNLOGGED;

ALTER TABLE doc_updates ENABLE ROW LEVEL SECURITY;
ALTER TABLE doc_updates FORCE ROW LEVEL SECURITY;
CREATE POLICY ws_isolation ON doc_updates USING (workspace_id = nullif(current_setting('app.workspace_id', true), '')::uuid) WITH CHECK (workspace_id = nullif(current_setting('app.workspace_id', true), '')::uuid);

ALTER TABLE doc_snapshots ENABLE ROW LEVEL SECURITY;
ALTER TABLE doc_snapshots FORCE ROW LEVEL SECURITY;
CREATE POLICY ws_isolation ON doc_snapshots USING (workspace_id = nullif(current_setting('app.workspace_id', true), '')::uuid) WITH CHECK (workspace_id = nullif(current_setting('app.workspace_id', true), '')::uuid);

ALTER TABLE doc_rooms ENABLE ROW LEVEL SECURITY;
ALTER TABLE doc_rooms FORCE ROW LEVEL SECURITY;
CREATE POLICY ws_isolation ON doc_rooms USING (workspace_id = nullif(current_setting('app.workspace_id', true), '')::uuid) WITH CHECK (workspace_id = nullif(current_setting('app.workspace_id', true), '')::uuid);

ALTER TABLE collab_connections ENABLE ROW LEVEL SECURITY;
ALTER TABLE collab_connections FORCE ROW LEVEL SECURITY;
CREATE POLICY ws_isolation ON collab_connections USING (workspace_id = nullif(current_setting('app.workspace_id', true), '')::uuid) WITH CHECK (workspace_id = nullif(current_setting('app.workspace_id', true), '')::uuid);

REVOKE ALL ON doc_updates, doc_updates_default, doc_snapshots, doc_rooms, collab_connections FROM PUBLIC;

GRANT SELECT, INSERT ON doc_updates, doc_updates_default TO draqen_app;

REVOKE UPDATE, DELETE ON doc_updates, doc_updates_default FROM draqen_app;

GRANT SELECT, INSERT, UPDATE, DELETE ON doc_snapshots, doc_rooms, collab_connections TO draqen_app;
