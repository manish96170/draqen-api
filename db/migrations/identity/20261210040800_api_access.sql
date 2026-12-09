-- +module: identity
-- +phase: expand
-- Owner: F02 (F02-48, data-model 01 section 9 step 10). app_users (3.20), api_keys and api_key_teams (3.21).
-- api_key_teams is described in prose in 3.21 (the generated schema.json does not list it, so it is the one table beyond the 43 of the row): PK (api_key_id, team_id),
-- composite foreign keys to api_keys (cascade) and teams, index (workspace_id, team_id), plus a surrogate id with a gen_random_uuid() default, never read, for the
-- UNIQUE (workspace_id, id) that migrationlint requires. OPEN item of the PR.
-- Not created here: app_users.oauth_app_id -> oauth_apps (oauth_apps is created by the next file but one, which adds the constraint).
-- Triggers: an app user must point at a users row of kind 'app' (3.20); a workspace key (kind 'workspace') must be owned by an app user (3.21).
-- Grants: draqen_app reads and manages these rows under RLS. key_hash is written but never read (column grant; the authorizer looks keys up through a definer function
-- of F01, not created here). The identity columns and the owner of a key are never updated.
-- +goose Up
CREATE TABLE app_users (
  id uuid NOT NULL,
  workspace_id uuid NOT NULL,
  user_id uuid NOT NULL,
  oauth_app_id uuid,
  name text NOT NULL,
  description text,
  is_active boolean NOT NULL DEFAULT true,
  created_by_id uuid NOT NULL,
  created_at timestamptz NOT NULL DEFAULT now(),
  updated_at timestamptz NOT NULL DEFAULT now(),
  PRIMARY KEY (id),
  UNIQUE (workspace_id, id),
  UNIQUE (user_id),
  FOREIGN KEY (workspace_id) REFERENCES workspaces (id) ON DELETE CASCADE,
  FOREIGN KEY (workspace_id, user_id) REFERENCES workspace_members (workspace_id, user_id),
  CONSTRAINT fk_app_users_created_by_id FOREIGN KEY (created_by_id) REFERENCES users (id)
);
CREATE INDEX ix_app_users_oauth_app ON app_users (workspace_id, oauth_app_id);

CREATE TABLE api_keys (
  id uuid NOT NULL,
  workspace_id uuid NOT NULL,
  owner_user_id uuid NOT NULL,
  kind text NOT NULL DEFAULT 'personal',
  name text NOT NULL,
  prefix text NOT NULL,
  key_hash bytea NOT NULL,
  scopes text[] NOT NULL DEFAULT '{read}',
  expires_at timestamptz,
  last_used_at timestamptz,
  last_used_ip inet,
  use_count bigint NOT NULL DEFAULT 0,
  rotated_from_id uuid,
  session_id uuid,
  audience text NOT NULL DEFAULT 'api',
  revoked_at timestamptz,
  revoked_by_id uuid,
  created_by_id uuid NOT NULL,
  created_at timestamptz NOT NULL DEFAULT now(),
  updated_at timestamptz NOT NULL DEFAULT now(),
  PRIMARY KEY (id),
  UNIQUE (workspace_id, id),
  UNIQUE (key_hash),
  FOREIGN KEY (workspace_id) REFERENCES workspaces (id) ON DELETE CASCADE,
  FOREIGN KEY (workspace_id, owner_user_id) REFERENCES workspace_members (workspace_id, user_id),
  FOREIGN KEY (workspace_id, session_id) REFERENCES user_sessions (workspace_id, id) ON DELETE CASCADE,
  CONSTRAINT fk_api_keys_created_by_id FOREIGN KEY (created_by_id) REFERENCES users (id),
  CONSTRAINT fk_api_keys_revoked_by_id FOREIGN KEY (revoked_by_id) REFERENCES users (id),
  CHECK (kind IN ('personal', 'workspace', 'explorer')),
  CHECK (scopes <@ ARRAY['read', 'write', 'admin'] AND cardinality(scopes) >= 1),
  CHECK ((kind = 'explorer') = (session_id IS NOT NULL)),
  CHECK (kind <> 'explorer' OR (expires_at IS NOT NULL AND scopes <@ ARRAY['read', 'write'])),
  CHECK (audience IN ('api', 'mcp')),
  CHECK (use_count >= 0)
);
CREATE INDEX ix_api_keys_owner ON api_keys (workspace_id, owner_user_id) WHERE revoked_at IS NULL;
CREATE INDEX ix_api_keys_kind ON api_keys (workspace_id, kind, created_at DESC);
CREATE INDEX ix_api_keys_expiry ON api_keys (expires_at) WHERE revoked_at IS NULL AND expires_at IS NOT NULL;
CREATE INDEX ix_api_keys_created_by ON api_keys (workspace_id, created_by_id, created_at DESC);
CREATE INDEX ix_api_keys_mcp ON api_keys (workspace_id, audience) WHERE audience = 'mcp' AND revoked_at IS NULL;

CREATE TABLE api_key_teams (
  workspace_id uuid NOT NULL,
  api_key_id uuid NOT NULL,
  team_id uuid NOT NULL,
  id uuid NOT NULL DEFAULT gen_random_uuid(),
  PRIMARY KEY (api_key_id, team_id),
  UNIQUE (workspace_id, id),
  FOREIGN KEY (workspace_id) REFERENCES workspaces (id) ON DELETE CASCADE,
  FOREIGN KEY (workspace_id, api_key_id) REFERENCES api_keys (workspace_id, id) ON DELETE CASCADE,
  FOREIGN KEY (workspace_id, team_id) REFERENCES teams (workspace_id, id)
);
CREATE INDEX ix_api_key_teams_team ON api_key_teams (workspace_id, team_id);

ALTER TABLE app_users ENABLE ROW LEVEL SECURITY;
ALTER TABLE app_users FORCE ROW LEVEL SECURITY;
CREATE POLICY ws_isolation ON app_users USING (workspace_id = nullif(current_setting('app.workspace_id', true), '')::uuid) WITH CHECK (workspace_id = nullif(current_setting('app.workspace_id', true), '')::uuid);
ALTER TABLE api_keys ENABLE ROW LEVEL SECURITY;
ALTER TABLE api_keys FORCE ROW LEVEL SECURITY;
CREATE POLICY ws_isolation ON api_keys USING (workspace_id = nullif(current_setting('app.workspace_id', true), '')::uuid) WITH CHECK (workspace_id = nullif(current_setting('app.workspace_id', true), '')::uuid);
ALTER TABLE api_key_teams ENABLE ROW LEVEL SECURITY;
ALTER TABLE api_key_teams FORCE ROW LEVEL SECURITY;
CREATE POLICY ws_isolation ON api_key_teams USING (workspace_id = nullif(current_setting('app.workspace_id', true), '')::uuid) WITH CHECK (workspace_id = nullif(current_setting('app.workspace_id', true), '')::uuid);
CREATE TRIGGER touch_updated_at BEFORE UPDATE ON app_users FOR EACH ROW EXECUTE FUNCTION set_updated_at();
CREATE TRIGGER touch_updated_at BEFORE UPDATE ON api_keys FOR EACH ROW EXECUTE FUNCTION set_updated_at();

CREATE FUNCTION identity.trg_app_user_kind() RETURNS trigger LANGUAGE plpgsql SET search_path = pg_catalog, public AS $f$
BEGIN
  IF NOT EXISTS (SELECT 1 FROM public.users u WHERE u.id = NEW.user_id AND u.kind = 'app') THEN
    RAISE EXCEPTION 'an app user needs a users row of kind app' USING ERRCODE = '23514';
  END IF;
  RETURN NEW;
END
$f$;
CREATE TRIGGER trg_app_user_kind BEFORE INSERT OR UPDATE OF user_id ON app_users FOR EACH ROW EXECUTE FUNCTION identity.trg_app_user_kind();

CREATE FUNCTION identity.trg_api_key_owner() RETURNS trigger LANGUAGE plpgsql SET search_path = pg_catalog, public AS $f$
BEGIN
  IF NEW.kind = 'workspace' AND NOT EXISTS (SELECT 1 FROM public.app_users a WHERE a.workspace_id = NEW.workspace_id AND a.user_id = NEW.owner_user_id) THEN
    RAISE EXCEPTION 'a workspace key must be owned by an app user' USING ERRCODE = '23514';
  END IF;
  RETURN NEW;
END
$f$;
CREATE TRIGGER trg_api_key_owner BEFORE INSERT OR UPDATE OF kind, owner_user_id ON api_keys FOR EACH ROW EXECUTE FUNCTION identity.trg_api_key_owner();

REVOKE ALL ON app_users, api_keys, api_key_teams FROM PUBLIC;
REVOKE ALL ON FUNCTION identity.trg_app_user_kind(), identity.trg_api_key_owner() FROM PUBLIC;
GRANT SELECT ON app_users TO draqen_app;
GRANT INSERT ON app_users TO draqen_app;
GRANT UPDATE (oauth_app_id, name, description, is_active, updated_at) ON app_users TO draqen_app;
GRANT DELETE ON app_users TO draqen_app;
GRANT SELECT (id, workspace_id, owner_user_id, kind, name, prefix, scopes, expires_at, last_used_at, last_used_ip, use_count, rotated_from_id, session_id, audience, revoked_at, revoked_by_id, created_by_id, created_at, updated_at) ON api_keys TO draqen_app;
GRANT INSERT ON api_keys TO draqen_app;
GRANT UPDATE (name, scopes, expires_at, last_used_at, last_used_ip, use_count, rotated_from_id, revoked_at, revoked_by_id, updated_at) ON api_keys TO draqen_app;
GRANT DELETE ON api_keys TO draqen_app;
GRANT SELECT ON api_key_teams TO draqen_app;
GRANT INSERT ON api_key_teams TO draqen_app;
GRANT DELETE ON api_key_teams TO draqen_app;
