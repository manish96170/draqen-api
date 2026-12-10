-- +module: views
-- +phase: expand
-- Owner: F07 module (views), written by F10 (F10-92, data-model 04 section 19 step 8). share_links (8.1): the token links of views, dashboards, roadmaps, release notes and documents, and the
-- TV mode. Only the sha256 of the token is stored. The resolvers auth.resolve_share and auth.touch_share belong to the identity auth set (request 17) and are not created here.
-- Deferred foreign keys (see the PR): restrict_customer_id -> customers is added by the customers module (F14-44, parent module later: option (b)); snapshot_file_id -> files is a
-- composite FK here (files is created by the issues module, earlier). revoked_by_id is a user reference to workspace_members.
-- Grants (draqen_app only): SELECT, INSERT, UPDATE and DELETE. RLS: ENABLE, FORCE and ws_isolation.
-- +goose Up
CREATE TABLE share_links (
  id uuid NOT NULL,
  workspace_id uuid NOT NULL,
  created_at timestamptz NOT NULL DEFAULT now(),
  updated_at timestamptz NOT NULL DEFAULT now(),
  created_by_type text NOT NULL DEFAULT 'user' CHECK (created_by_type IN ('user', 'app', 'system', 'rule')),
  created_by_id uuid,
  target_type text NOT NULL CHECK (target_type IN ('view', 'dashboard', 'roadmap', 'release_notes', 'document')),
  target_id uuid,
  purpose text NOT NULL DEFAULT 'share' CHECK (purpose IN ('share', 'tv')),
  token_hash bytea NOT NULL UNIQUE,
  token_prefix text NOT NULL,
  mode text NOT NULL DEFAULT 'live' CHECK (mode IN ('live', 'public_snapshot')),
  permission_ceiling text NOT NULL DEFAULT 'view' CHECK (permission_ceiling IN ('view')),
  restrict_customer_id uuid,
  restrict_mode text NOT NULL DEFAULT 'visibility' CHECK (restrict_mode IN ('visibility', 'login')),
  config jsonb NOT NULL DEFAULT '{}',
  expires_at timestamptz NOT NULL,
  revoked_at timestamptz,
  revoked_by_id uuid,
  snapshot_file_id uuid,
  snapshot_refreshed_at timestamptz,
  snapshot_refresh_interval_s int,
  access_count bigint NOT NULL DEFAULT 0,
  last_accessed_at timestamptz,
  PRIMARY KEY (id),
  UNIQUE (workspace_id, id),
  FOREIGN KEY (workspace_id) REFERENCES workspaces (id) ON DELETE CASCADE,
  CHECK (target_type = 'roadmap' OR target_id IS NOT NULL),
  CHECK (target_type <> 'document' OR restrict_customer_id IS NULL),
  CHECK (purpose <> 'tv' OR target_type = 'dashboard'),
  CONSTRAINT fk_share_links_snapshot_file_id FOREIGN KEY (workspace_id, snapshot_file_id) REFERENCES files (workspace_id, id),
  CONSTRAINT fk_share_links_revoked_by_id FOREIGN KEY (workspace_id, revoked_by_id) REFERENCES workspace_members (workspace_id, user_id)
);

CREATE TRIGGER touch_updated_at BEFORE UPDATE ON share_links FOR EACH ROW EXECUTE FUNCTION set_updated_at();

CREATE INDEX ix_share_links_target ON share_links (workspace_id, target_type, target_id) WHERE revoked_at IS NULL;
CREATE INDEX ix_share_links_expiry ON share_links (workspace_id, expires_at) WHERE revoked_at IS NULL;
CREATE INDEX ix_share_links_restrict_customer_id ON share_links (workspace_id, restrict_customer_id) WHERE restrict_customer_id IS NOT NULL;
CREATE INDEX ix_share_links_snapshot_file_id ON share_links (workspace_id, snapshot_file_id) WHERE snapshot_file_id IS NOT NULL;
CREATE INDEX ix_share_links_revoked_by_id ON share_links (workspace_id, revoked_by_id) WHERE revoked_by_id IS NOT NULL;

ALTER TABLE share_links ENABLE ROW LEVEL SECURITY;
ALTER TABLE share_links FORCE ROW LEVEL SECURITY;
CREATE POLICY ws_isolation ON share_links USING (workspace_id = nullif(current_setting('app.workspace_id', true), '')::uuid) WITH CHECK (workspace_id = nullif(current_setting('app.workspace_id', true), '')::uuid);

REVOKE ALL ON share_links FROM PUBLIC;

GRANT SELECT, INSERT, UPDATE, DELETE ON share_links TO draqen_app;
