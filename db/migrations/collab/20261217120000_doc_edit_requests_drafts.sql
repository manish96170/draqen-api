-- +module: collab
-- +phase: expand
-- Owner: F12 module (collab), unit F12-U31 (R-F12-14 and R-F12-15, data-model 04 sections 13.12 and 13.13). doc_edit_requests holds the takeover requests of lock mode: id (gen_random_uuid() default) is the
-- primary key and the tenant key target, a partial unique index allows one pending request per (document_id, requester_id), the holder bar reads (document_id, created_at) of the pending rows and the
-- expiry job reads (expires_at) of the pending rows. The foreign key to documents is ON DELETE CASCADE (a purged document takes its requests with it, as collab_chunks does); requester_id and
-- resolved_by_id point at workspace_members. doc_drafts holds one private server draft per (document_id, user_id) with a surrogate id (gen_random_uuid() default) for the tenant key, fillfactor 70 (frequent updates), the encoding check, the expiry index and the
-- recovery index; content_z must be set exactly when encoding is not json (the spec says "set otherwise"). The unique key (workspace_id, document_id, user_id) is the target of the composite key of
-- doc_draft_deltas (F12-U40, not in this file). The lock columns, content_version and the touch_updated_at WHEN clause of documents already exist (20261210120000_documents.sql); the heartbeat rule
-- rule is proved by tests/roles/f12_u31_lock_triggers_dbtest_test.go; the content_version bump is service-side (13.1, R-F12-13: written by the lock-mode PUT, restore and compaction), no trigger changes here. The settings seeds (docs.collab.enabled, docs.collab.max_editors_per_room,
-- docs.collab.instance_max_editors) are registry rows of the config module and are not written here (see the PR). RLS: ENABLE, FORCE and ws_isolation. Grants: draqen_app SELECT, INSERT, UPDATE and DELETE.
-- +goose Up
CREATE TABLE doc_edit_requests (
  id uuid NOT NULL DEFAULT gen_random_uuid(),
  workspace_id uuid NOT NULL,
  document_id uuid NOT NULL,
  requester_id uuid NOT NULL,
  message text CHECK (char_length(message) <= 140),
  state text NOT NULL DEFAULT 'pending' CHECK (state IN ('pending', 'granted', 'denied', 'expired', 'cancelled')),
  created_at timestamptz NOT NULL DEFAULT now(),
  expires_at timestamptz NOT NULL,
  notified_at timestamptz,
  resolved_at timestamptz,
  resolved_by_id uuid,
  PRIMARY KEY (id),
  UNIQUE (workspace_id, id),
  FOREIGN KEY (workspace_id) REFERENCES workspaces (id) ON DELETE CASCADE,
  CONSTRAINT fk_doc_edit_requests_document_id FOREIGN KEY (workspace_id, document_id) REFERENCES documents (workspace_id, id) ON DELETE CASCADE,
  CONSTRAINT fk_doc_edit_requests_requester_id FOREIGN KEY (workspace_id, requester_id) REFERENCES workspace_members (workspace_id, user_id),
  CONSTRAINT fk_doc_edit_requests_resolved_by_id FOREIGN KEY (workspace_id, resolved_by_id) REFERENCES workspace_members (workspace_id, user_id)
);
CREATE UNIQUE INDEX ux_doc_edit_requests_pending ON doc_edit_requests (document_id, requester_id) WHERE state = 'pending';
CREATE INDEX ix_doc_edit_requests_document_state ON doc_edit_requests (workspace_id, document_id, state);
CREATE INDEX ix_doc_edit_requests_fifo ON doc_edit_requests (document_id, created_at) WHERE state = 'pending';
CREATE INDEX ix_doc_edit_requests_expiry ON doc_edit_requests (expires_at) WHERE state = 'pending';
CREATE INDEX ix_doc_edit_requests_requester_id ON doc_edit_requests (workspace_id, requester_id);
CREATE INDEX ix_doc_edit_requests_resolved_by_id ON doc_edit_requests (workspace_id, resolved_by_id) WHERE resolved_by_id IS NOT NULL;

CREATE TABLE doc_drafts (
  id uuid NOT NULL DEFAULT gen_random_uuid(),
  workspace_id uuid NOT NULL,
  document_id uuid NOT NULL,
  user_id uuid NOT NULL,
  base_content_version bigint NOT NULL,
  lock_epoch int,
  seq bigint NOT NULL DEFAULT 0,
  encoding text NOT NULL DEFAULT 'json' CHECK (encoding IN ('json', 'gzip', 'zstd')),
  content_json jsonb,
  content_z bytea,
  content_hash bytea NOT NULL,
  content_bytes int NOT NULL,
  compressed_bytes int NOT NULL,
  device text,
  updated_at timestamptz NOT NULL DEFAULT now(),
  expires_at timestamptz NOT NULL,
  PRIMARY KEY (document_id, user_id),
  UNIQUE (workspace_id, id),
  UNIQUE (workspace_id, document_id, user_id),
  CHECK ((encoding = 'json') = (content_json IS NOT NULL)),
  CHECK ((encoding = 'json') = (content_z IS NULL)),
  FOREIGN KEY (workspace_id) REFERENCES workspaces (id) ON DELETE CASCADE,
  CONSTRAINT fk_doc_drafts_document_id FOREIGN KEY (workspace_id, document_id) REFERENCES documents (workspace_id, id) ON DELETE CASCADE,
  CONSTRAINT fk_doc_drafts_user_id FOREIGN KEY (workspace_id, user_id) REFERENCES workspace_members (workspace_id, user_id)
) WITH (fillfactor = 70);
CREATE INDEX ix_doc_drafts_expires ON doc_drafts (expires_at);
CREATE INDEX ix_doc_drafts_recovery ON doc_drafts (workspace_id, user_id, updated_at DESC);

ALTER TABLE doc_edit_requests ENABLE ROW LEVEL SECURITY;
ALTER TABLE doc_edit_requests FORCE ROW LEVEL SECURITY;
CREATE POLICY ws_isolation ON doc_edit_requests USING (workspace_id = nullif(current_setting('app.workspace_id', true), '')::uuid) WITH CHECK (workspace_id = nullif(current_setting('app.workspace_id', true), '')::uuid);
ALTER TABLE doc_drafts ENABLE ROW LEVEL SECURITY;
ALTER TABLE doc_drafts FORCE ROW LEVEL SECURITY;
CREATE POLICY ws_isolation ON doc_drafts USING (workspace_id = nullif(current_setting('app.workspace_id', true), '')::uuid) WITH CHECK (workspace_id = nullif(current_setting('app.workspace_id', true), '')::uuid);

REVOKE ALL ON doc_edit_requests, doc_drafts FROM PUBLIC;
GRANT SELECT, INSERT, UPDATE, DELETE ON doc_edit_requests, doc_drafts TO draqen_app;
