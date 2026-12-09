-- +module: identity
-- +phase: expand
-- Owner: F02 (F02-48, step 10). app_users, api_keys (data-model 01 sections 3.20 and 3.21, with audience, explorer keys and session_id of the F19 and
-- F28 additions in their final shape) and api_key_teams. api_key_teams is described in 3.21 and plan step 10 but is not in schema.json (the extractor
-- reads a table only from a column table); it is created here with a surrogate id like the other composite key tables (open question). The foreign key
-- app_users.oauth_app_id -> oauth_apps is added by the next file (ON DELETE SET NULL (oauth_app_id)). The key hash is never readable by draqen_app
-- (column list); lookup for authentication is authn.lookup_api_key (definer, F01). Triggers: an app user needs users.kind = 'app'; a workspace key
-- is owned by an app user. The escalation check (D-02) and the key policy are service rules.
-- +goose Up

CREATE TABLE app_users (
  id uuid NOT NULL,
  workspace_id uuid NOT NULL REFERENCES workspaces (id),
  user_id uuid NOT NULL,
  oauth_app_id uuid,
  name text NOT NULL,
  description text,
  is_active boolean NOT NULL DEFAULT true,
  created_by_id uuid NOT NULL REFERENCES users (id),
  created_at timestamptz NOT NULL DEFAULT now(),
  updated_at timestamptz NOT NULL DEFAULT now(),
  PRIMARY KEY (id),
  UNIQUE (workspace_id, id),
  UNIQUE (user_id),
  FOREIGN KEY (workspace_id, user_id) REFERENCES workspace_members (workspace_id, user_id)
);
CREATE INDEX ix_app_users_oauth_app ON app_users (workspace_id, oauth_app_id);

CREATE TABLE api_keys (
  id uuid NOT NULL,
  workspace_id uuid NOT NULL REFERENCES workspaces (id),
  owner_user_id uuid NOT NULL,
  kind text NOT NULL DEFAULT 'personal' CHECK (kind IN ('personal', 'workspace', 'explorer')),
  name text NOT NULL,
  prefix text NOT NULL,
  key_hash bytea NOT NULL,
  scopes text[] NOT NULL DEFAULT '{read}' CHECK (scopes <@ ARRAY['read', 'write', 'admin'] AND cardinality(scopes) >= 1),
  expires_at timestamptz,
  last_used_at timestamptz,
  last_used_ip inet,
  use_count bigint NOT NULL DEFAULT 0 CHECK (use_count >= 0),
  rotated_from_id uuid,
  session_id uuid,
  audience text NOT NULL DEFAULT 'api' CHECK (audience IN ('api', 'mcp')),
  revoked_at timestamptz,
  revoked_by_id uuid REFERENCES users (id),
  created_by_id uuid NOT NULL REFERENCES users (id),
  created_at timestamptz NOT NULL DEFAULT now(),
  updated_at timestamptz NOT NULL DEFAULT now(),
  PRIMARY KEY (id),
  UNIQUE (workspace_id, id),
  UNIQUE (key_hash),
  FOREIGN KEY (workspace_id, owner_user_id) REFERENCES workspace_members (workspace_id, user_id),
  FOREIGN KEY (workspace_id, session_id) REFERENCES user_sessions (workspace_id, id) ON DELETE CASCADE,
  CHECK ((kind = 'explorer') = (session_id IS NOT NULL)),
  CHECK (kind <> 'explorer' OR (expires_at IS NOT NULL AND scopes <@ ARRAY['read', 'write']))
);
CREATE INDEX ix_api_keys_owner ON api_keys (workspace_id, owner_user_id) WHERE revoked_at IS NULL;
CREATE INDEX ix_api_keys_kind ON api_keys (workspace_id, kind, created_at DESC);
CREATE INDEX ix_api_keys_expiry ON api_keys (expires_at) WHERE revoked_at IS NULL AND expires_at IS NOT NULL;
CREATE INDEX ix_api_keys_created_by ON api_keys (workspace_id, created_by_id, created_at DESC);
CREATE INDEX ix_api_keys_mcp ON api_keys (workspace_id, audience) WHERE audience = 'mcp' AND revoked_at IS NULL;
CREATE INDEX ix_api_keys_session_id ON api_keys (workspace_id, session_id) WHERE session_id IS NOT NULL;

CREATE TABLE api_key_teams (
  workspace_id uuid NOT NULL REFERENCES workspaces (id),
  api_key_id uuid NOT NULL,
  team_id uuid NOT NULL,
  id uuid NOT NULL DEFAULT gen_random_uuid(),
  PRIMARY KEY (api_key_id, team_id),
  UNIQUE (workspace_id, id),
  FOREIGN KEY (workspace_id, api_key_id) REFERENCES api_keys (workspace_id, id) ON DELETE CASCADE,
  FOREIGN KEY (workspace_id, team_id) REFERENCES teams (workspace_id, id)
);
CREATE INDEX ix_api_key_teams_team ON api_key_teams (workspace_id, team_id);

CREATE FUNCTION identity.app_user_check() RETURNS trigger LANGUAGE plpgsql SET search_path = pg_catalog AS $f$
BEGIN
  IF NOT EXISTS (SELECT 1 FROM public.users u WHERE u.id = NEW.user_id AND u.kind = 'app') THEN
    RAISE EXCEPTION 'an app user needs a users row of kind app' USING ERRCODE = '23514';
  END IF;
  RETURN NEW;
END
$f$;

CREATE FUNCTION identity.api_key_check() RETURNS trigger LANGUAGE plpgsql SET search_path = pg_catalog AS $f$
BEGIN
  IF NEW.kind = 'workspace' AND NOT EXISTS (SELECT 1 FROM public.app_users a WHERE a.workspace_id = NEW.workspace_id AND a.user_id = NEW.owner_user_id) THEN
    RAISE EXCEPTION 'a workspace key is owned by an app user' USING ERRCODE = '23514';
  END IF;
  RETURN NEW;
END
$f$;

REVOKE ALL ON FUNCTION identity.app_user_check(), identity.api_key_check() FROM PUBLIC;
CREATE TRIGGER trg_app_user_kind AFTER INSERT OR UPDATE OF user_id ON app_users FOR EACH ROW EXECUTE FUNCTION identity.app_user_check();
CREATE TRIGGER trg_api_key_workspace_owner AFTER INSERT OR UPDATE OF kind, owner_user_id ON api_keys FOR EACH ROW EXECUTE FUNCTION identity.api_key_check();

REVOKE ALL ON app_users, api_keys, api_key_teams FROM PUBLIC;
ALTER TABLE app_users ENABLE ROW LEVEL SECURITY;
ALTER TABLE app_users FORCE ROW LEVEL SECURITY;
CREATE POLICY ws_isolation ON app_users USING (workspace_id = nullif(current_setting('app.workspace_id', true), '')::uuid) WITH CHECK (workspace_id = nullif(current_setting('app.workspace_id', true), '')::uuid);
CREATE TRIGGER touch_updated_at BEFORE UPDATE ON app_users FOR EACH ROW EXECUTE FUNCTION identity.touch_updated_at();
ALTER TABLE api_keys ENABLE ROW LEVEL SECURITY;
ALTER TABLE api_keys FORCE ROW LEVEL SECURITY;
CREATE POLICY ws_isolation ON api_keys USING (workspace_id = nullif(current_setting('app.workspace_id', true), '')::uuid) WITH CHECK (workspace_id = nullif(current_setting('app.workspace_id', true), '')::uuid);
CREATE TRIGGER touch_updated_at BEFORE UPDATE ON api_keys FOR EACH ROW EXECUTE FUNCTION identity.touch_updated_at();
ALTER TABLE api_key_teams ENABLE ROW LEVEL SECURITY;
ALTER TABLE api_key_teams FORCE ROW LEVEL SECURITY;
CREATE POLICY ws_isolation ON api_key_teams USING (workspace_id = nullif(current_setting('app.workspace_id', true), '')::uuid) WITH CHECK (workspace_id = nullif(current_setting('app.workspace_id', true), '')::uuid);
GRANT SELECT (id, workspace_id, user_id, oauth_app_id, name, description, is_active, created_by_id, created_at, updated_at) ON app_users TO draqen_app;
GRANT INSERT (id, workspace_id, user_id, oauth_app_id, name, description, is_active, created_by_id, created_at, updated_at) ON app_users TO draqen_app;
GRANT UPDATE (id, workspace_id, user_id, oauth_app_id, name, description, is_active, created_by_id, created_at, updated_at) ON app_users TO draqen_app;
GRANT DELETE ON app_users TO draqen_app;
GRANT SELECT (id, workspace_id, owner_user_id, kind, name, prefix, scopes, expires_at, last_used_at, last_used_ip, use_count, rotated_from_id, session_id,
  audience, revoked_at, revoked_by_id, created_by_id, created_at, updated_at) ON api_keys TO draqen_app;
GRANT INSERT (id, workspace_id, owner_user_id, kind, name, prefix, key_hash, scopes, expires_at, last_used_at, last_used_ip, use_count, rotated_from_id,
  session_id, audience, revoked_at, revoked_by_id, created_by_id, created_at, updated_at) ON api_keys TO draqen_app;
GRANT UPDATE (id, workspace_id, owner_user_id, kind, name, prefix, scopes, expires_at, last_used_at, last_used_ip, use_count, rotated_from_id, session_id,
  audience, revoked_at, revoked_by_id, created_by_id, created_at, updated_at) ON api_keys TO draqen_app;
GRANT DELETE ON api_keys TO draqen_app;
GRANT SELECT (workspace_id, api_key_id, team_id, id) ON api_key_teams TO draqen_app;
GRANT INSERT (workspace_id, api_key_id, team_id, id) ON api_key_teams TO draqen_app;
GRANT UPDATE (workspace_id, api_key_id, team_id, id) ON api_key_teams TO draqen_app;
GRANT DELETE ON api_key_teams TO draqen_app;
