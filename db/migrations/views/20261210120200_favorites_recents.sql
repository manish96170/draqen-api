-- +module: views
-- +phase: expand
-- Owner: F07 module (views), written by F10 (F10-92, data-model 04 section 19 step 10). favorite_folders (10.1b), favorites (10.1), recent_items (10.2) and recent_searches (10.3).
-- Polymorphic target_id columns have no foreign key by design (cleaned by the <entity>.deleted consumer). recent_items keeps its natural key and gets id with a gen_random_uuid() default.
-- Grants (draqen_app only): SELECT, INSERT, UPDATE and DELETE. RLS: ENABLE, FORCE and ws_isolation.
-- +goose Up
CREATE TABLE favorite_folders (
  id uuid NOT NULL,
  workspace_id uuid NOT NULL,
  created_at timestamptz NOT NULL DEFAULT now(),
  updated_at timestamptz NOT NULL DEFAULT now(),
  user_id uuid NOT NULL,
  name text NOT NULL CHECK (char_length(name) BETWEEN 1 AND 60),
  sort_key text COLLATE "C" NOT NULL,
  PRIMARY KEY (id),
  UNIQUE (workspace_id, id),
  FOREIGN KEY (workspace_id) REFERENCES workspaces (id) ON DELETE CASCADE,
  CONSTRAINT fk_favorite_folders_user_id FOREIGN KEY (workspace_id, user_id) REFERENCES workspace_members (workspace_id, user_id)
);

CREATE TRIGGER touch_updated_at BEFORE UPDATE ON favorite_folders FOR EACH ROW EXECUTE FUNCTION set_updated_at();

CREATE UNIQUE INDEX ux_favorite_folders_name ON favorite_folders (user_id, lower(name));
CREATE INDEX ix_favorite_folders_order ON favorite_folders (workspace_id, user_id, sort_key, id);

CREATE TABLE favorites (
  id uuid NOT NULL,
  workspace_id uuid NOT NULL,
  created_at timestamptz NOT NULL DEFAULT now(),
  updated_at timestamptz NOT NULL DEFAULT now(),
  user_id uuid NOT NULL,
  target_type text NOT NULL CHECK (target_type IN ('issue', 'project', 'view', 'dashboard', 'document', 'cycle', 'team', 'kb_article', 'customer', 'roadmap')),
  target_id uuid NOT NULL,
  sort_key text COLLATE "C" NOT NULL,
  folder_id uuid,
  PRIMARY KEY (id),
  UNIQUE (workspace_id, id),
  FOREIGN KEY (workspace_id) REFERENCES workspaces (id) ON DELETE CASCADE,
  UNIQUE (user_id, target_type, target_id),
  CONSTRAINT fk_favorites_user_id FOREIGN KEY (workspace_id, user_id) REFERENCES workspace_members (workspace_id, user_id),
  CONSTRAINT fk_favorites_folder_id FOREIGN KEY (workspace_id, folder_id) REFERENCES favorite_folders (workspace_id, id) ON DELETE SET NULL (folder_id)
);

CREATE TRIGGER touch_updated_at BEFORE UPDATE ON favorites FOR EACH ROW EXECUTE FUNCTION set_updated_at();

CREATE INDEX ix_favorites_sidebar ON favorites (workspace_id, user_id, sort_key, id);
CREATE INDEX ix_favorites_target ON favorites (workspace_id, target_type, target_id);
CREATE INDEX ix_favorites_folder ON favorites (workspace_id, folder_id) WHERE folder_id IS NOT NULL;

CREATE TABLE recent_items (
  id uuid NOT NULL DEFAULT gen_random_uuid(),
  workspace_id uuid NOT NULL,
  user_id uuid NOT NULL,
  target_type text NOT NULL CHECK (target_type IN ('issue', 'project', 'view', 'dashboard', 'document', 'cycle', 'team', 'kb_article', 'customer', 'roadmap')),
  target_id uuid NOT NULL,
  visited_at timestamptz NOT NULL DEFAULT now(),
  visit_count int NOT NULL DEFAULT 1,
  UNIQUE (workspace_id, id),
  FOREIGN KEY (workspace_id) REFERENCES workspaces (id) ON DELETE CASCADE,
  PRIMARY KEY (user_id, target_type, target_id),
  CONSTRAINT fk_recent_items_user_id FOREIGN KEY (workspace_id, user_id) REFERENCES workspace_members (workspace_id, user_id)
);

CREATE INDEX ix_recent_items_user ON recent_items (workspace_id, user_id, visited_at DESC, target_type, target_id);

CREATE TABLE recent_searches (
  id uuid NOT NULL,
  workspace_id uuid NOT NULL,
  created_at timestamptz NOT NULL DEFAULT now(),
  user_id uuid NOT NULL,
  query text NOT NULL CHECK (char_length(query) <= 500),
  filters jsonb,
  result_count int,
  PRIMARY KEY (id),
  UNIQUE (workspace_id, id),
  FOREIGN KEY (workspace_id) REFERENCES workspaces (id) ON DELETE CASCADE,
  CONSTRAINT fk_recent_searches_user_id FOREIGN KEY (workspace_id, user_id) REFERENCES workspace_members (workspace_id, user_id)
);

CREATE UNIQUE INDEX ux_recent_searches_query ON recent_searches (user_id, md5(query));
CREATE INDEX ix_recent_searches_user ON recent_searches (workspace_id, user_id, created_at DESC);

ALTER TABLE favorite_folders ENABLE ROW LEVEL SECURITY;
ALTER TABLE favorite_folders FORCE ROW LEVEL SECURITY;
CREATE POLICY ws_isolation ON favorite_folders USING (workspace_id = nullif(current_setting('app.workspace_id', true), '')::uuid) WITH CHECK (workspace_id = nullif(current_setting('app.workspace_id', true), '')::uuid);

ALTER TABLE favorites ENABLE ROW LEVEL SECURITY;
ALTER TABLE favorites FORCE ROW LEVEL SECURITY;
CREATE POLICY ws_isolation ON favorites USING (workspace_id = nullif(current_setting('app.workspace_id', true), '')::uuid) WITH CHECK (workspace_id = nullif(current_setting('app.workspace_id', true), '')::uuid);

ALTER TABLE recent_items ENABLE ROW LEVEL SECURITY;
ALTER TABLE recent_items FORCE ROW LEVEL SECURITY;
CREATE POLICY ws_isolation ON recent_items USING (workspace_id = nullif(current_setting('app.workspace_id', true), '')::uuid) WITH CHECK (workspace_id = nullif(current_setting('app.workspace_id', true), '')::uuid);

ALTER TABLE recent_searches ENABLE ROW LEVEL SECURITY;
ALTER TABLE recent_searches FORCE ROW LEVEL SECURITY;
CREATE POLICY ws_isolation ON recent_searches USING (workspace_id = nullif(current_setting('app.workspace_id', true), '')::uuid) WITH CHECK (workspace_id = nullif(current_setting('app.workspace_id', true), '')::uuid);

REVOKE ALL ON favorite_folders, favorites, recent_items, recent_searches FROM PUBLIC;

GRANT SELECT, INSERT, UPDATE, DELETE ON favorite_folders, favorites, recent_items, recent_searches TO draqen_app;
