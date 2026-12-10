-- +module: docs
-- +phase: expand
-- Owner: F12 module (docs), written by F10 (F10-92, data-model 04 section 19 step 14 and 21 (072, 073: the columns of documents in their final shape). documents (13.1), document_versions
-- (13.2), document_comments (13.3), document_templates (13.4) and document_links (13.5). The lock-mode, draft and collab-request tables of F12-U01, F12-U31 and F12-U40 are not created here;
-- the lock columns of documents (edit_lock_*, content_version, content_mode, mode_handover) are part of the table as 13.1 defines it.
-- Trigger touch_updated_at has a WHEN clause (13.1): it does not run, so updated_at does not move, when only last_seq, last_edited_at, last_edited_by_id, collab_state or the lock heartbeat
-- columns (edit_lock_until, edit_lock_conn, edit_lock_since, edit_lock_last_beat_at) changed; a change of edit_lock_holder, edit_lock_epoch, edit_lock_idle_since or mode_handover does run it.
-- Deferred or absent foreign keys (see the PR): documents.customer_id -> customers is added by the customers module (F14-44); documents.import_job_id has none (import_jobs is a platform table of
-- F00-U106, not merged); cycles.review_document_id -> documents is the next file (parent module later). document_links.target_id is polymorphic and has no foreign key by design.
-- document_links keeps the surrogate id of the DB fix pass and two partial unique indexes as natural keys. Documents are internal in v1 (visibility check); no guest or customer policy applies.
-- Grants (draqen_app only): SELECT, INSERT, UPDATE and DELETE on every table of the module. RLS: ENABLE, FORCE and ws_isolation on all five tables.
-- +goose Up
CREATE TABLE documents (
  id uuid NOT NULL,
  workspace_id uuid NOT NULL,
  created_at timestamptz NOT NULL DEFAULT now(),
  updated_at timestamptz NOT NULL DEFAULT now(),
  archived_at timestamptz,
  deleted_at timestamptz,
  version int NOT NULL DEFAULT 1,
  created_by_type text NOT NULL DEFAULT 'user' CHECK (created_by_type IN ('user', 'app', 'system', 'rule')),
  created_by_id uuid,
  origin text NOT NULL DEFAULT 'native' CHECK (origin IN ('native', 'imported', 'synced')),
  origin_source text,
  import_job_id uuid,
  scope_type text NOT NULL CHECK (scope_type IN ('workspace', 'team', 'project', 'cycle', 'customer')),
  team_id uuid,
  project_id uuid,
  cycle_id uuid,
  customer_id uuid,
  parent_id uuid,
  title text NOT NULL DEFAULT '' CHECK (char_length(title) <= 200),
  icon text,
  sort_key text COLLATE "C" NOT NULL,
  content_json jsonb,
  content_text text,
  content_seq bigint NOT NULL DEFAULT 0,
  last_seq bigint NOT NULL DEFAULT 0,
  snapshot_seq bigint NOT NULL DEFAULT 0,
  collab_state text NOT NULL DEFAULT 'idle' CHECK (collab_state IN ('idle', 'active', 'compacting', 'locked')),
  status text NOT NULL DEFAULT 'active' CHECK (status IN ('active', 'template_instance')),
  visibility text NOT NULL DEFAULT 'internal' CHECK (visibility IN ('internal')),
  last_edited_by_id uuid,
  last_edited_at timestamptz,
  is_folder boolean NOT NULL DEFAULT false,
  edit_lock_holder uuid,
  edit_lock_until timestamptz,
  edit_lock_conn text,
  edit_lock_since timestamptz,
  edit_lock_epoch int NOT NULL DEFAULT 0,
  edit_lock_idle_since timestamptz,
  edit_lock_last_beat_at timestamptz,
  content_version bigint NOT NULL DEFAULT 0,
  content_mode text NOT NULL DEFAULT 'lock' CHECK (content_mode IN ('lock', 'yjs')),
  mode_handover text CHECK (mode_handover IN ('to_yjs', 'to_lock')),
  word_count int NOT NULL DEFAULT 0,
  search tsvector GENERATED ALWAYS AS (to_tsvector('simple', title || ' ' || coalesce(content_text, ''))) STORED,
  PRIMARY KEY (id),
  UNIQUE (workspace_id, id),
  FOREIGN KEY (workspace_id) REFERENCES workspaces (id) ON DELETE CASCADE,
  CHECK ((scope_type = 'workspace' AND team_id IS NULL AND project_id IS NULL AND cycle_id IS NULL AND customer_id IS NULL) OR (scope_type = 'team' AND team_id IS NOT NULL AND project_id IS NULL AND cycle_id IS NULL AND customer_id IS NULL) OR (scope_type = 'project' AND project_id IS NOT NULL AND team_id IS NULL AND cycle_id IS NULL AND customer_id IS NULL) OR (scope_type = 'cycle' AND cycle_id IS NOT NULL AND team_id IS NULL AND project_id IS NULL AND customer_id IS NULL) OR (scope_type = 'customer' AND customer_id IS NOT NULL AND team_id IS NULL AND project_id IS NULL AND cycle_id IS NULL)),
  CHECK (parent_id <> id),
  CONSTRAINT fk_documents_team_id FOREIGN KEY (workspace_id, team_id) REFERENCES teams (workspace_id, id),
  CONSTRAINT fk_documents_project_id FOREIGN KEY (workspace_id, project_id) REFERENCES projects (workspace_id, id),
  CONSTRAINT fk_documents_cycle_id FOREIGN KEY (workspace_id, cycle_id) REFERENCES cycles (workspace_id, id),
  CONSTRAINT fk_documents_parent_id FOREIGN KEY (workspace_id, parent_id) REFERENCES documents (workspace_id, id),
  CONSTRAINT fk_documents_last_edited_by_id FOREIGN KEY (workspace_id, last_edited_by_id) REFERENCES workspace_members (workspace_id, user_id),
  CONSTRAINT fk_documents_edit_lock_holder FOREIGN KEY (workspace_id, edit_lock_holder) REFERENCES workspace_members (workspace_id, user_id)
);

CREATE UNIQUE INDEX ux_documents_cycle ON documents (cycle_id) WHERE scope_type = 'cycle' AND deleted_at IS NULL;
CREATE INDEX ix_documents_project_tree ON documents (workspace_id, scope_type, project_id, parent_id, sort_key, id) WHERE deleted_at IS NULL;
CREATE INDEX ix_documents_team_tree ON documents (workspace_id, scope_type, team_id, parent_id, sort_key, id) WHERE deleted_at IS NULL;
CREATE INDEX ix_documents_cycle_tree ON documents (workspace_id, scope_type, cycle_id, parent_id, sort_key, id) WHERE deleted_at IS NULL;
CREATE INDEX ix_documents_tree ON documents (workspace_id, parent_id, sort_key, id) WHERE deleted_at IS NULL;
CREATE INDEX ix_documents_updated ON documents (workspace_id, updated_at DESC, id DESC) WHERE deleted_at IS NULL;
CREATE INDEX ix_documents_search ON documents USING gin (search);
CREATE INDEX ix_documents_title_trgm ON documents USING gin (title gin_trgm_ops);
CREATE INDEX ix_documents_customer_id ON documents (workspace_id, customer_id) WHERE customer_id IS NOT NULL;
CREATE INDEX ix_documents_import_job_id ON documents (workspace_id, import_job_id) WHERE import_job_id IS NOT NULL;
CREATE INDEX ix_documents_project_id ON documents (workspace_id, project_id) WHERE project_id IS NOT NULL;
CREATE INDEX ix_documents_team_id ON documents (workspace_id, team_id) WHERE team_id IS NOT NULL;
CREATE INDEX ix_documents_cycle_id ON documents (workspace_id, cycle_id) WHERE cycle_id IS NOT NULL;
CREATE INDEX ix_documents_last_edited_by_id ON documents (workspace_id, last_edited_by_id) WHERE last_edited_by_id IS NOT NULL;
CREATE INDEX ix_documents_edit_lock_holder ON documents (workspace_id, edit_lock_holder) WHERE edit_lock_holder IS NOT NULL;

CREATE TRIGGER touch_updated_at BEFORE UPDATE ON documents FOR EACH ROW WHEN ((OLD.id, OLD.workspace_id, OLD.created_at, OLD.archived_at, OLD.deleted_at, OLD.version, OLD.created_by_type, OLD.created_by_id, OLD.origin, OLD.origin_source, OLD.import_job_id, OLD.scope_type, OLD.team_id, OLD.project_id, OLD.cycle_id, OLD.customer_id, OLD.parent_id, OLD.title, OLD.icon, OLD.sort_key, OLD.content_json, OLD.content_text, OLD.content_seq, OLD.snapshot_seq, OLD.status, OLD.visibility, OLD.is_folder, OLD.edit_lock_holder, OLD.edit_lock_epoch, OLD.edit_lock_idle_since, OLD.content_version, OLD.content_mode, OLD.mode_handover, OLD.word_count) IS DISTINCT FROM (NEW.id, NEW.workspace_id, NEW.created_at, NEW.archived_at, NEW.deleted_at, NEW.version, NEW.created_by_type, NEW.created_by_id, NEW.origin, NEW.origin_source, NEW.import_job_id, NEW.scope_type, NEW.team_id, NEW.project_id, NEW.cycle_id, NEW.customer_id, NEW.parent_id, NEW.title, NEW.icon, NEW.sort_key, NEW.content_json, NEW.content_text, NEW.content_seq, NEW.snapshot_seq, NEW.status, NEW.visibility, NEW.is_folder, NEW.edit_lock_holder, NEW.edit_lock_epoch, NEW.edit_lock_idle_since, NEW.content_version, NEW.content_mode, NEW.mode_handover, NEW.word_count)) EXECUTE FUNCTION set_updated_at();

CREATE TABLE document_versions (
  id uuid NOT NULL,
  workspace_id uuid NOT NULL,
  created_at timestamptz NOT NULL DEFAULT now(),
  updated_at timestamptz NOT NULL DEFAULT now(),
  document_id uuid NOT NULL,
  version_no int NOT NULL,
  title text,
  content_json jsonb NOT NULL,
  content_text text NOT NULL,
  ydoc_seq bigint NOT NULL,
  reason text NOT NULL CHECK (reason IN ('auto', 'manual', 'restore', 'publish', 'template_apply')),
  label text,
  authors uuid[] NOT NULL DEFAULT '{}',
  size_bytes int,
  PRIMARY KEY (id),
  UNIQUE (workspace_id, id),
  FOREIGN KEY (workspace_id) REFERENCES workspaces (id) ON DELETE CASCADE,
  UNIQUE (document_id, version_no),
  CONSTRAINT fk_document_versions_document_id FOREIGN KEY (workspace_id, document_id) REFERENCES documents (workspace_id, id) ON DELETE CASCADE
);

CREATE TRIGGER touch_updated_at BEFORE UPDATE ON document_versions FOR EACH ROW EXECUTE FUNCTION set_updated_at();

CREATE INDEX ix_document_versions_history ON document_versions (workspace_id, document_id, created_at DESC, id DESC);

CREATE TABLE document_comments (
  id uuid NOT NULL,
  workspace_id uuid NOT NULL,
  created_at timestamptz NOT NULL DEFAULT now(),
  updated_at timestamptz NOT NULL DEFAULT now(),
  created_by_type text NOT NULL DEFAULT 'user' CHECK (created_by_type IN ('user', 'app', 'system', 'rule')),
  created_by_id uuid,
  archived_at timestamptz,
  deleted_at timestamptz,
  document_id uuid NOT NULL,
  parent_id uuid,
  author_id uuid NOT NULL,
  body_json jsonb NOT NULL,
  body_text text NOT NULL,
  anchor jsonb,
  quoted_text text CHECK (char_length(quoted_text) <= 300),
  resolved_at timestamptz,
  resolved_by_id uuid,
  edited_at timestamptz,
  is_orphaned boolean NOT NULL DEFAULT false,
  PRIMARY KEY (id),
  UNIQUE (workspace_id, id),
  FOREIGN KEY (workspace_id) REFERENCES workspaces (id) ON DELETE CASCADE,
  CONSTRAINT fk_document_comments_document_id FOREIGN KEY (workspace_id, document_id) REFERENCES documents (workspace_id, id),
  CONSTRAINT fk_document_comments_parent_id FOREIGN KEY (workspace_id, parent_id) REFERENCES document_comments (workspace_id, id),
  CONSTRAINT fk_document_comments_author_id FOREIGN KEY (workspace_id, author_id) REFERENCES workspace_members (workspace_id, user_id),
  CONSTRAINT fk_document_comments_resolved_by_id FOREIGN KEY (workspace_id, resolved_by_id) REFERENCES workspace_members (workspace_id, user_id)
);

CREATE TRIGGER touch_updated_at BEFORE UPDATE ON document_comments FOR EACH ROW EXECUTE FUNCTION set_updated_at();

CREATE INDEX ix_document_comments_panel ON document_comments (workspace_id, document_id, created_at, id) WHERE deleted_at IS NULL;
CREATE INDEX ix_document_comments_open ON document_comments (workspace_id, document_id) WHERE resolved_at IS NULL AND deleted_at IS NULL AND anchor IS NOT NULL;
CREATE INDEX ix_document_comments_author ON document_comments (workspace_id, author_id, created_at DESC);
CREATE INDEX ix_document_comments_parent_id ON document_comments (workspace_id, parent_id) WHERE parent_id IS NOT NULL;
CREATE INDEX ix_document_comments_resolved_by_id ON document_comments (workspace_id, resolved_by_id) WHERE resolved_by_id IS NOT NULL;

CREATE TABLE document_templates (
  id uuid NOT NULL,
  workspace_id uuid NOT NULL,
  created_at timestamptz NOT NULL DEFAULT now(),
  updated_at timestamptz NOT NULL DEFAULT now(),
  archived_at timestamptz,
  deleted_at timestamptz,
  version int NOT NULL DEFAULT 1,
  created_by_type text NOT NULL DEFAULT 'user' CHECK (created_by_type IN ('user', 'app', 'system', 'rule')),
  created_by_id uuid,
  key text,
  name text NOT NULL,
  description text,
  scope_type text NOT NULL DEFAULT 'workspace' CHECK (scope_type IN ('workspace', 'team', 'project')),
  team_id uuid,
  content_json jsonb NOT NULL,
  suggested_title text,
  is_system boolean NOT NULL DEFAULT false,
  sort_key text COLLATE "C" NOT NULL,
  PRIMARY KEY (id),
  UNIQUE (workspace_id, id),
  FOREIGN KEY (workspace_id) REFERENCES workspaces (id) ON DELETE CASCADE,
  CONSTRAINT fk_document_templates_team_id FOREIGN KEY (workspace_id, team_id) REFERENCES teams (workspace_id, id)
);

CREATE TRIGGER touch_updated_at BEFORE UPDATE ON document_templates FOR EACH ROW EXECUTE FUNCTION set_updated_at();

CREATE UNIQUE INDEX ux_document_templates_key ON document_templates (workspace_id, key) WHERE key IS NOT NULL;
CREATE INDEX ix_document_templates_scope ON document_templates (workspace_id, scope_type, team_id, sort_key);
CREATE INDEX ix_document_templates_team_id ON document_templates (workspace_id, team_id) WHERE team_id IS NOT NULL;

CREATE TABLE document_links (
  id uuid NOT NULL,
  workspace_id uuid NOT NULL,
  created_at timestamptz NOT NULL DEFAULT now(),
  document_id uuid NOT NULL,
  target_type text NOT NULL CHECK (target_type IN ('issue', 'project', 'document', 'view', 'dashboard', 'customer', 'user', 'kb_article', 'url')),
  target_id uuid,
  url text,
  link_kind text NOT NULL CHECK (link_kind IN ('mention', 'issue_ref', 'embed', 'link')),
  PRIMARY KEY (id),
  UNIQUE (workspace_id, id),
  FOREIGN KEY (workspace_id) REFERENCES workspaces (id) ON DELETE CASCADE,
  CHECK ((target_type = 'url') = (url IS NOT NULL)),
  CONSTRAINT fk_document_links_document_id FOREIGN KEY (workspace_id, document_id) REFERENCES documents (workspace_id, id) ON DELETE CASCADE
);

CREATE UNIQUE INDEX ux_document_links_target ON document_links (document_id, target_type, target_id, link_kind) WHERE target_type <> 'url';
CREATE UNIQUE INDEX ux_document_links_url ON document_links (document_id, md5(url)) WHERE target_type = 'url';
CREATE INDEX ix_document_links_target ON document_links (workspace_id, target_type, target_id);
CREATE INDEX ix_document_links_document ON document_links (workspace_id, document_id);

ALTER TABLE documents ENABLE ROW LEVEL SECURITY;
ALTER TABLE documents FORCE ROW LEVEL SECURITY;
CREATE POLICY ws_isolation ON documents USING (workspace_id = nullif(current_setting('app.workspace_id', true), '')::uuid) WITH CHECK (workspace_id = nullif(current_setting('app.workspace_id', true), '')::uuid);

ALTER TABLE document_versions ENABLE ROW LEVEL SECURITY;
ALTER TABLE document_versions FORCE ROW LEVEL SECURITY;
CREATE POLICY ws_isolation ON document_versions USING (workspace_id = nullif(current_setting('app.workspace_id', true), '')::uuid) WITH CHECK (workspace_id = nullif(current_setting('app.workspace_id', true), '')::uuid);

ALTER TABLE document_comments ENABLE ROW LEVEL SECURITY;
ALTER TABLE document_comments FORCE ROW LEVEL SECURITY;
CREATE POLICY ws_isolation ON document_comments USING (workspace_id = nullif(current_setting('app.workspace_id', true), '')::uuid) WITH CHECK (workspace_id = nullif(current_setting('app.workspace_id', true), '')::uuid);

ALTER TABLE document_templates ENABLE ROW LEVEL SECURITY;
ALTER TABLE document_templates FORCE ROW LEVEL SECURITY;
CREATE POLICY ws_isolation ON document_templates USING (workspace_id = nullif(current_setting('app.workspace_id', true), '')::uuid) WITH CHECK (workspace_id = nullif(current_setting('app.workspace_id', true), '')::uuid);

ALTER TABLE document_links ENABLE ROW LEVEL SECURITY;
ALTER TABLE document_links FORCE ROW LEVEL SECURITY;
CREATE POLICY ws_isolation ON document_links USING (workspace_id = nullif(current_setting('app.workspace_id', true), '')::uuid) WITH CHECK (workspace_id = nullif(current_setting('app.workspace_id', true), '')::uuid);

REVOKE ALL ON documents, document_versions, document_comments, document_templates, document_links FROM PUBLIC;

GRANT SELECT, INSERT, UPDATE, DELETE ON documents, document_versions, document_comments, document_templates, document_links TO draqen_app;
