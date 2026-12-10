-- +module: views
-- +phase: expand
-- Owner: F07 module (views), written by F10 (F10-92, data-model 04 section 19 steps 9 and 21 (041a)). saved_views (9.1), saved_view_versions (9.2), saved_view_shares (9.3),
-- saved_view_subscriptions (9.4), saved_view_subscription_seen (9.5) and saved_view_pins (9.6), with the matcher columns of 041a (last_match_sync_id on the subscriptions, notified_at on
-- the seen rows and its delivery index) created with the tables, not as a second file: a plain CREATE INDEX on an existing table would need CONCURRENTLY. System views are seeded by blueprint code.
-- Surrogate keys: saved_view_versions and saved_view_subscription_seen keep their natural primary key and get id with a gen_random_uuid() default (only for UNIQUE (workspace_id, id)).
-- saved_views.owner_id is a user reference to workspace_members. Polymorphic target_id columns (shares) have no foreign key by design. Guests and customers read only customer_visible views
-- (restrictive policy, 14.1). Grants (draqen_app only): SELECT, INSERT, UPDATE and DELETE. RLS: ENABLE, FORCE and ws_isolation on all six tables.
-- +goose Up
CREATE TABLE saved_views (
  id uuid NOT NULL,
  workspace_id uuid NOT NULL,
  created_at timestamptz NOT NULL DEFAULT now(),
  updated_at timestamptz NOT NULL DEFAULT now(),
  archived_at timestamptz,
  deleted_at timestamptz,
  version int NOT NULL DEFAULT 1,
  created_by_type text NOT NULL DEFAULT 'user' CHECK (created_by_type IN ('user', 'app', 'system', 'rule')),
  created_by_id uuid,
  entity_type text NOT NULL CHECK (entity_type IN ('issue', 'project', 'customer', 'initiative')),
  scope text NOT NULL CHECK (scope IN ('personal', 'team', 'workspace')),
  owner_id uuid NOT NULL,
  team_id uuid,
  name text NOT NULL CHECK (char_length(name) BETWEEN 1 AND 120),
  description text,
  icon text,
  color text,
  filter jsonb NOT NULL DEFAULT '{}' CHECK (jsonb_typeof(filter) = 'object' AND octet_length(filter::text) <= 65536),
  filter_schema_version smallint NOT NULL DEFAULT 1,
  query_text text,
  display jsonb NOT NULL DEFAULT '{}',
  display_schema_version smallint NOT NULL DEFAULT 1,
  insights jsonb CHECK (insights IS NULL OR (jsonb_typeof(insights) = 'object' AND octet_length(insights::text) <= 4096)),
  is_system boolean NOT NULL DEFAULT false,
  system_key text,
  customer_visible boolean NOT NULL DEFAULT false,
  sort_key text COLLATE "C" NOT NULL,
  last_version_no int NOT NULL DEFAULT 1,
  last_run_ms int,
  last_run_at timestamptz,
  search tsvector GENERATED ALWAYS AS (to_tsvector('simple', coalesce(name, '') || ' ' || coalesce(description, ''))) STORED,
  PRIMARY KEY (id),
  UNIQUE (workspace_id, id),
  FOREIGN KEY (workspace_id) REFERENCES workspaces (id) ON DELETE CASCADE,
  CHECK ((scope = 'team') = (team_id IS NOT NULL)),
  CHECK (NOT is_system OR system_key IS NOT NULL),
  CHECK (NOT is_system OR scope IN ('team', 'workspace')),
  CHECK (entity_type <> 'customer' OR scope IN ('workspace', 'personal')),
  CONSTRAINT fk_saved_views_owner_id FOREIGN KEY (workspace_id, owner_id) REFERENCES workspace_members (workspace_id, user_id),
  CONSTRAINT fk_saved_views_team_id FOREIGN KEY (workspace_id, team_id) REFERENCES teams (workspace_id, id)
);

CREATE TRIGGER touch_updated_at BEFORE UPDATE ON saved_views FOR EACH ROW EXECUTE FUNCTION set_updated_at();

CREATE UNIQUE INDEX ux_saved_views_system_key ON saved_views (workspace_id, coalesce(team_id, '00000000-0000-0000-0000-000000000000'::uuid), system_key) WHERE system_key IS NOT NULL;
CREATE INDEX ix_saved_views_tabs ON saved_views (workspace_id, entity_type, scope, sort_key, id) WHERE deleted_at IS NULL AND archived_at IS NULL;
CREATE INDEX ix_saved_views_personal ON saved_views (workspace_id, owner_id, entity_type, sort_key, id) WHERE deleted_at IS NULL;
CREATE INDEX ix_saved_views_team ON saved_views (workspace_id, team_id, entity_type, sort_key, id) WHERE deleted_at IS NULL;
CREATE INDEX ix_saved_views_updated ON saved_views (workspace_id, updated_at DESC, id DESC);
CREATE INDEX ix_saved_views_name_trgm ON saved_views USING gin (name gin_trgm_ops);
CREATE INDEX ix_saved_views_search ON saved_views USING gin (search);

CREATE TABLE saved_view_versions (
  id uuid NOT NULL DEFAULT gen_random_uuid(),
  workspace_id uuid NOT NULL,
  saved_view_id uuid NOT NULL,
  version_no int NOT NULL,
  name text NOT NULL,
  filter jsonb NOT NULL,
  filter_schema_version smallint NOT NULL DEFAULT 1,
  display jsonb NOT NULL,
  display_schema_version smallint NOT NULL DEFAULT 1,
  query_text text,
  changed_by_id uuid,
  change_note text,
  created_at timestamptz NOT NULL DEFAULT now(),
  UNIQUE (workspace_id, id),
  FOREIGN KEY (workspace_id) REFERENCES workspaces (id) ON DELETE CASCADE,
  PRIMARY KEY (saved_view_id, version_no),
  CONSTRAINT fk_saved_view_versions_saved_view_id FOREIGN KEY (workspace_id, saved_view_id) REFERENCES saved_views (workspace_id, id) ON DELETE CASCADE,
  CONSTRAINT fk_saved_view_versions_changed_by_id FOREIGN KEY (workspace_id, changed_by_id) REFERENCES workspace_members (workspace_id, user_id)
);

CREATE INDEX ix_saved_view_versions_changed_by ON saved_view_versions (workspace_id, changed_by_id, created_at DESC);

CREATE TABLE saved_view_shares (
  id uuid NOT NULL,
  workspace_id uuid NOT NULL,
  created_at timestamptz NOT NULL DEFAULT now(),
  updated_at timestamptz NOT NULL DEFAULT now(),
  created_by_type text NOT NULL DEFAULT 'user' CHECK (created_by_type IN ('user', 'app', 'system', 'rule')),
  created_by_id uuid,
  saved_view_id uuid NOT NULL,
  target_type text NOT NULL CHECK (target_type IN ('user', 'group', 'role', 'team', 'customer', 'workspace')),
  target_id uuid,
  permission text NOT NULL DEFAULT 'view' CHECK (permission IN ('view', 'edit')),
  expires_at timestamptz,
  PRIMARY KEY (id),
  UNIQUE (workspace_id, id),
  FOREIGN KEY (workspace_id) REFERENCES workspaces (id) ON DELETE CASCADE,
  CHECK (target_type <> 'customer' OR permission = 'view'),
  CONSTRAINT fk_saved_view_shares_saved_view_id FOREIGN KEY (workspace_id, saved_view_id) REFERENCES saved_views (workspace_id, id)
);

CREATE TRIGGER touch_updated_at BEFORE UPDATE ON saved_view_shares FOR EACH ROW EXECUTE FUNCTION set_updated_at();

CREATE UNIQUE INDEX ux_saved_view_shares_target ON saved_view_shares (saved_view_id, target_type, coalesce(target_id, '00000000-0000-0000-0000-000000000000'::uuid));
CREATE INDEX ix_saved_view_shares_target ON saved_view_shares (workspace_id, target_type, target_id, saved_view_id);
CREATE INDEX ix_saved_view_shares_view ON saved_view_shares (workspace_id, saved_view_id);

CREATE TABLE saved_view_subscriptions (
  id uuid NOT NULL,
  workspace_id uuid NOT NULL,
  created_at timestamptz NOT NULL DEFAULT now(),
  updated_at timestamptz NOT NULL DEFAULT now(),
  saved_view_id uuid NOT NULL,
  user_id uuid NOT NULL,
  channels jsonb NOT NULL DEFAULT '{"inbox":true}',
  delivery text NOT NULL DEFAULT 'instant' CHECK (delivery IN ('instant', 'daily', 'weekly')),
  last_checked_at timestamptz NOT NULL DEFAULT now(),
  next_check_at timestamptz NOT NULL DEFAULT now(),
  is_paused boolean NOT NULL DEFAULT false,
  last_match_sync_id bigint NOT NULL DEFAULT 0,
  error_count int NOT NULL DEFAULT 0,
  last_error text,
  PRIMARY KEY (id),
  UNIQUE (workspace_id, id),
  FOREIGN KEY (workspace_id) REFERENCES workspaces (id) ON DELETE CASCADE,
  UNIQUE (saved_view_id, user_id),
  CONSTRAINT fk_saved_view_subscriptions_saved_view_id FOREIGN KEY (workspace_id, saved_view_id) REFERENCES saved_views (workspace_id, id),
  CONSTRAINT fk_saved_view_subscriptions_user_id FOREIGN KEY (workspace_id, user_id) REFERENCES workspace_members (workspace_id, user_id) ON DELETE CASCADE
);

CREATE TRIGGER touch_updated_at BEFORE UPDATE ON saved_view_subscriptions FOR EACH ROW EXECUTE FUNCTION set_updated_at();

CREATE INDEX ix_saved_view_subscriptions_due ON saved_view_subscriptions (next_check_at) WHERE NOT is_paused;
CREATE INDEX ix_saved_view_subscriptions_user ON saved_view_subscriptions (workspace_id, user_id);

CREATE TABLE saved_view_subscription_seen (
  id uuid NOT NULL DEFAULT gen_random_uuid(),
  workspace_id uuid NOT NULL,
  subscription_id uuid NOT NULL,
  entity_id uuid NOT NULL,
  first_matched_at timestamptz NOT NULL DEFAULT now(),
  notified_at timestamptz,
  UNIQUE (workspace_id, id),
  FOREIGN KEY (workspace_id) REFERENCES workspaces (id) ON DELETE CASCADE,
  PRIMARY KEY (subscription_id, entity_id),
  CONSTRAINT fk_saved_view_subscription_seen_subscription_id FOREIGN KEY (workspace_id, subscription_id) REFERENCES saved_view_subscriptions (workspace_id, id) ON DELETE CASCADE
);

CREATE INDEX ix_saved_view_subscription_seen_purge ON saved_view_subscription_seen (workspace_id, first_matched_at);
CREATE INDEX ix_saved_view_subscription_seen_batch ON saved_view_subscription_seen (workspace_id, subscription_id, first_matched_at) WHERE notified_at IS NULL;

CREATE TABLE saved_view_pins (
  id uuid NOT NULL,
  workspace_id uuid NOT NULL,
  created_at timestamptz NOT NULL DEFAULT now(),
  updated_at timestamptz NOT NULL DEFAULT now(),
  saved_view_id uuid NOT NULL,
  pin_type text NOT NULL CHECK (pin_type IN ('team_tab', 'sidebar')),
  team_id uuid,
  user_id uuid,
  sort_key text COLLATE "C" NOT NULL,
  PRIMARY KEY (id),
  UNIQUE (workspace_id, id),
  FOREIGN KEY (workspace_id) REFERENCES workspaces (id) ON DELETE CASCADE,
  CONSTRAINT fk_saved_view_pins_saved_view_id FOREIGN KEY (workspace_id, saved_view_id) REFERENCES saved_views (workspace_id, id),
  CONSTRAINT fk_saved_view_pins_team_id FOREIGN KEY (workspace_id, team_id) REFERENCES teams (workspace_id, id),
  CONSTRAINT fk_saved_view_pins_user_id FOREIGN KEY (workspace_id, user_id) REFERENCES workspace_members (workspace_id, user_id)
);

CREATE TRIGGER touch_updated_at BEFORE UPDATE ON saved_view_pins FOR EACH ROW EXECUTE FUNCTION set_updated_at();

CREATE UNIQUE INDEX ux_saved_view_pins_key ON saved_view_pins (saved_view_id, pin_type, coalesce(team_id, '00000000-0000-0000-0000-000000000000'::uuid), coalesce(user_id, '00000000-0000-0000-0000-000000000000'::uuid));
CREATE INDEX ix_saved_view_pins_team ON saved_view_pins (workspace_id, team_id, pin_type, sort_key) WHERE pin_type = 'team_tab';
CREATE INDEX ix_saved_view_pins_user ON saved_view_pins (workspace_id, user_id, sort_key) WHERE pin_type = 'sidebar';

ALTER TABLE saved_views ENABLE ROW LEVEL SECURITY;
ALTER TABLE saved_views FORCE ROW LEVEL SECURITY;
CREATE POLICY ws_isolation ON saved_views USING (workspace_id = nullif(current_setting('app.workspace_id', true), '')::uuid) WITH CHECK (workspace_id = nullif(current_setting('app.workspace_id', true), '')::uuid);

ALTER TABLE saved_view_versions ENABLE ROW LEVEL SECURITY;
ALTER TABLE saved_view_versions FORCE ROW LEVEL SECURITY;
CREATE POLICY ws_isolation ON saved_view_versions USING (workspace_id = nullif(current_setting('app.workspace_id', true), '')::uuid) WITH CHECK (workspace_id = nullif(current_setting('app.workspace_id', true), '')::uuid);

ALTER TABLE saved_view_shares ENABLE ROW LEVEL SECURITY;
ALTER TABLE saved_view_shares FORCE ROW LEVEL SECURITY;
CREATE POLICY ws_isolation ON saved_view_shares USING (workspace_id = nullif(current_setting('app.workspace_id', true), '')::uuid) WITH CHECK (workspace_id = nullif(current_setting('app.workspace_id', true), '')::uuid);

ALTER TABLE saved_view_subscriptions ENABLE ROW LEVEL SECURITY;
ALTER TABLE saved_view_subscriptions FORCE ROW LEVEL SECURITY;
CREATE POLICY ws_isolation ON saved_view_subscriptions USING (workspace_id = nullif(current_setting('app.workspace_id', true), '')::uuid) WITH CHECK (workspace_id = nullif(current_setting('app.workspace_id', true), '')::uuid);

ALTER TABLE saved_view_subscription_seen ENABLE ROW LEVEL SECURITY;
ALTER TABLE saved_view_subscription_seen FORCE ROW LEVEL SECURITY;
CREATE POLICY ws_isolation ON saved_view_subscription_seen USING (workspace_id = nullif(current_setting('app.workspace_id', true), '')::uuid) WITH CHECK (workspace_id = nullif(current_setting('app.workspace_id', true), '')::uuid);

ALTER TABLE saved_view_pins ENABLE ROW LEVEL SECURITY;
ALTER TABLE saved_view_pins FORCE ROW LEVEL SECURITY;
CREATE POLICY ws_isolation ON saved_view_pins USING (workspace_id = nullif(current_setting('app.workspace_id', true), '')::uuid) WITH CHECK (workspace_id = nullif(current_setting('app.workspace_id', true), '')::uuid);

CREATE POLICY member_type_guard ON saved_views AS RESTRICTIVE TO draqen_app USING (coalesce(nullif(current_setting('app.member_type', true), ''), 'customer') = 'internal' OR customer_visible);

REVOKE ALL ON saved_views, saved_view_versions, saved_view_shares, saved_view_subscriptions, saved_view_subscription_seen, saved_view_pins FROM PUBLIC;

GRANT SELECT, INSERT, UPDATE, DELETE ON saved_views, saved_view_versions, saved_view_shares, saved_view_subscriptions, saved_view_subscription_seen, saved_view_pins TO draqen_app;
