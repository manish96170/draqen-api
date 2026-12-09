-- +module: identity
-- +phase: expand
-- Owner: F02 (F02-48, data-model 01 section 9 step 11). oauth_apps, oauth_grants, oauth_auth_codes, oauth_tokens (3.22) and oauth_auth_requests (3.22a), and the foreign
-- key app_users.oauth_app_id -> oauth_apps (ON DELETE SET NULL of the column, NOT VALID then VALIDATE: app_users was created by the previous file).
-- oauth_auth_codes has the natural key code_hash and no id: surrogate id with a gen_random_uuid() default, never read, for UNIQUE (workspace_id, id).
-- Not created here (steps after 18, F19 and F28): oauth_instance_clients, oauth_grants.instance_client_id and the nullable oauth_app_id of first-party clients.
-- oauth_auth_requests.instance_client_id is therefore a plain text column without a foreign key.
-- Grants: draqen_app reads (never client_secret_hash, code_hash, token_hash, request_hash: column grants), creates, edits and purges under RLS (a secret hash is written at creation; its rotation and the delete of an app need a definer path, not created here: other tables point at oauth_apps). The token endpoint resolves
-- the client through a definer function of F19 (not created here).
-- +goose Up
CREATE TABLE oauth_apps (
  id uuid NOT NULL,
  workspace_id uuid NOT NULL,
  client_id text NOT NULL,
  client_secret_hash bytea,
  name text NOT NULL,
  description text,
  developer_name text,
  logo_file_id uuid,
  redirect_uris text[] NOT NULL,
  scopes text[] NOT NULL DEFAULT '{read}',
  is_public_client boolean NOT NULL DEFAULT false,
  status text NOT NULL DEFAULT 'pending_approval',
  approved_by_id uuid,
  approved_at timestamptz,
  created_by_id uuid NOT NULL,
  created_at timestamptz NOT NULL DEFAULT now(),
  updated_at timestamptz NOT NULL DEFAULT now(),
  version int NOT NULL DEFAULT 1,
  PRIMARY KEY (id),
  UNIQUE (workspace_id, id),
  UNIQUE (client_id),
  FOREIGN KEY (workspace_id) REFERENCES workspaces (id) ON DELETE CASCADE,
  CONSTRAINT fk_oauth_apps_created_by_id FOREIGN KEY (created_by_id) REFERENCES users (id),
  CONSTRAINT fk_oauth_apps_approved_by_id FOREIGN KEY (approved_by_id) REFERENCES users (id),
  CHECK (status IN ('pending_approval', 'active', 'suspended', 'revoked')),
  CHECK (version >= 1)
);
CREATE INDEX ix_oauth_apps_status ON oauth_apps (workspace_id, status);

CREATE TABLE oauth_grants (
  id uuid NOT NULL,
  workspace_id uuid NOT NULL,
  oauth_app_id uuid NOT NULL,
  actor text NOT NULL,
  grantor_user_id uuid NOT NULL,
  acting_user_id uuid NOT NULL,
  audience text NOT NULL DEFAULT 'api',
  scopes text[] NOT NULL,
  team_ids uuid[] NOT NULL DEFAULT '{}',
  last_used_at timestamptz,
  revoked_at timestamptz,
  created_at timestamptz NOT NULL DEFAULT now(),
  updated_at timestamptz NOT NULL DEFAULT now(),
  PRIMARY KEY (id),
  UNIQUE (workspace_id, id),
  FOREIGN KEY (workspace_id) REFERENCES workspaces (id) ON DELETE CASCADE,
  FOREIGN KEY (workspace_id, oauth_app_id) REFERENCES oauth_apps (workspace_id, id),
  CONSTRAINT fk_oauth_grants_grantor_user_id FOREIGN KEY (grantor_user_id) REFERENCES users (id),
  CONSTRAINT fk_oauth_grants_acting_user_id FOREIGN KEY (acting_user_id) REFERENCES users (id),
  CHECK (actor IN ('user', 'app')),
  CHECK (audience IN ('api', 'mcp'))
);
CREATE UNIQUE INDEX ux_oauth_grants_live ON oauth_grants (oauth_app_id, grantor_user_id, actor, audience) WHERE revoked_at IS NULL;
CREATE INDEX ix_oauth_grants_app ON oauth_grants (workspace_id, oauth_app_id) WHERE revoked_at IS NULL;
CREATE INDEX ix_oauth_grants_grantor ON oauth_grants (workspace_id, grantor_user_id) WHERE revoked_at IS NULL;

CREATE TABLE oauth_auth_codes (
  code_hash bytea NOT NULL,
  workspace_id uuid NOT NULL,
  oauth_app_id uuid NOT NULL,
  grantor_user_id uuid NOT NULL,
  actor text NOT NULL,
  audience text NOT NULL DEFAULT 'api',
  scopes text[] NOT NULL,
  redirect_uri text NOT NULL,
  code_challenge text NOT NULL,
  code_challenge_method text NOT NULL DEFAULT 'S256',
  expires_at timestamptz NOT NULL,
  consumed_at timestamptz,
  created_at timestamptz NOT NULL DEFAULT now(),
  id uuid NOT NULL DEFAULT gen_random_uuid(),
  PRIMARY KEY (code_hash),
  UNIQUE (workspace_id, id),
  FOREIGN KEY (workspace_id) REFERENCES workspaces (id) ON DELETE CASCADE,
  FOREIGN KEY (workspace_id, oauth_app_id) REFERENCES oauth_apps (workspace_id, id),
  CONSTRAINT fk_oauth_auth_codes_grantor_user_id FOREIGN KEY (grantor_user_id) REFERENCES users (id),
  CHECK (actor IN ('user', 'app')),
  CHECK (audience IN ('api', 'mcp')),
  CHECK (code_challenge_method = 'S256')
);
CREATE INDEX ix_oauth_auth_codes_expires_at ON oauth_auth_codes (expires_at);
CREATE INDEX ix_oauth_auth_codes_app ON oauth_auth_codes (workspace_id, oauth_app_id);

CREATE TABLE oauth_tokens (
  id uuid NOT NULL,
  workspace_id uuid NOT NULL,
  grant_id uuid NOT NULL,
  kind text NOT NULL,
  token_hash bytea NOT NULL,
  expires_at timestamptz NOT NULL,
  revoked_at timestamptz,
  rotated_to_id uuid,
  last_used_at timestamptz,
  ip inet,
  user_agent text,
  created_at timestamptz NOT NULL DEFAULT now(),
  PRIMARY KEY (id),
  UNIQUE (workspace_id, id),
  UNIQUE (token_hash),
  FOREIGN KEY (workspace_id) REFERENCES workspaces (id) ON DELETE CASCADE,
  FOREIGN KEY (workspace_id, grant_id) REFERENCES oauth_grants (workspace_id, id) ON DELETE CASCADE,
  FOREIGN KEY (workspace_id, rotated_to_id) REFERENCES oauth_tokens (workspace_id, id),
  CHECK (kind IN ('access', 'refresh'))
);
CREATE INDEX ix_oauth_tokens_grant ON oauth_tokens (workspace_id, grant_id) WHERE revoked_at IS NULL;
CREATE INDEX ix_oauth_tokens_expires_at ON oauth_tokens (expires_at);
CREATE INDEX ix_oauth_tokens_rotated_to_id ON oauth_tokens (workspace_id, rotated_to_id) WHERE rotated_to_id IS NOT NULL;

CREATE TABLE oauth_auth_requests (
  id uuid NOT NULL,
  workspace_id uuid NOT NULL,
  request_hash bytea NOT NULL,
  oauth_app_id uuid,
  instance_client_id text,
  audience text NOT NULL DEFAULT 'api',
  params jsonb NOT NULL,
  session_id uuid,
  expires_at timestamptz NOT NULL,
  consumed_at timestamptz,
  created_at timestamptz NOT NULL DEFAULT now(),
  PRIMARY KEY (id),
  UNIQUE (workspace_id, id),
  UNIQUE (request_hash),
  FOREIGN KEY (workspace_id) REFERENCES workspaces (id) ON DELETE CASCADE,
  FOREIGN KEY (workspace_id, oauth_app_id) REFERENCES oauth_apps (workspace_id, id),
  FOREIGN KEY (workspace_id, session_id) REFERENCES user_sessions (workspace_id, id) ON DELETE CASCADE,
  CHECK (audience IN ('api', 'mcp')),
  CHECK (num_nonnulls(oauth_app_id, instance_client_id) = 1)
);
CREATE INDEX ix_oauth_auth_requests_expires_at ON oauth_auth_requests (expires_at);

ALTER TABLE app_users ADD CONSTRAINT fk_app_users_oauth_app_id FOREIGN KEY (workspace_id, oauth_app_id) REFERENCES oauth_apps (workspace_id, id) ON DELETE SET NULL (oauth_app_id) NOT VALID;
ALTER TABLE app_users VALIDATE CONSTRAINT fk_app_users_oauth_app_id;

ALTER TABLE oauth_apps ENABLE ROW LEVEL SECURITY;
ALTER TABLE oauth_apps FORCE ROW LEVEL SECURITY;
CREATE POLICY ws_isolation ON oauth_apps USING (workspace_id = nullif(current_setting('app.workspace_id', true), '')::uuid) WITH CHECK (workspace_id = nullif(current_setting('app.workspace_id', true), '')::uuid);
ALTER TABLE oauth_grants ENABLE ROW LEVEL SECURITY;
ALTER TABLE oauth_grants FORCE ROW LEVEL SECURITY;
CREATE POLICY ws_isolation ON oauth_grants USING (workspace_id = nullif(current_setting('app.workspace_id', true), '')::uuid) WITH CHECK (workspace_id = nullif(current_setting('app.workspace_id', true), '')::uuid);
ALTER TABLE oauth_auth_codes ENABLE ROW LEVEL SECURITY;
ALTER TABLE oauth_auth_codes FORCE ROW LEVEL SECURITY;
CREATE POLICY ws_isolation ON oauth_auth_codes USING (workspace_id = nullif(current_setting('app.workspace_id', true), '')::uuid) WITH CHECK (workspace_id = nullif(current_setting('app.workspace_id', true), '')::uuid);
ALTER TABLE oauth_tokens ENABLE ROW LEVEL SECURITY;
ALTER TABLE oauth_tokens FORCE ROW LEVEL SECURITY;
CREATE POLICY ws_isolation ON oauth_tokens USING (workspace_id = nullif(current_setting('app.workspace_id', true), '')::uuid) WITH CHECK (workspace_id = nullif(current_setting('app.workspace_id', true), '')::uuid);
ALTER TABLE oauth_auth_requests ENABLE ROW LEVEL SECURITY;
ALTER TABLE oauth_auth_requests FORCE ROW LEVEL SECURITY;
CREATE POLICY ws_isolation ON oauth_auth_requests USING (workspace_id = nullif(current_setting('app.workspace_id', true), '')::uuid) WITH CHECK (workspace_id = nullif(current_setting('app.workspace_id', true), '')::uuid);
CREATE TRIGGER touch_updated_at BEFORE UPDATE ON oauth_apps FOR EACH ROW EXECUTE FUNCTION set_updated_at();
CREATE TRIGGER touch_updated_at BEFORE UPDATE ON oauth_grants FOR EACH ROW EXECUTE FUNCTION set_updated_at();

REVOKE ALL ON oauth_apps, oauth_grants, oauth_auth_codes, oauth_tokens, oauth_auth_requests FROM PUBLIC;
GRANT SELECT (id, workspace_id, client_id, name, description, developer_name, logo_file_id, redirect_uris, scopes, is_public_client, status, approved_by_id, approved_at, created_by_id, created_at, updated_at, version) ON oauth_apps TO draqen_app;
GRANT INSERT ON oauth_apps TO draqen_app;
GRANT UPDATE (name, description, developer_name, logo_file_id, redirect_uris, scopes, is_public_client, status, approved_by_id, approved_at, version, updated_at) ON oauth_apps TO draqen_app;
GRANT SELECT ON oauth_grants TO draqen_app;
GRANT INSERT ON oauth_grants TO draqen_app;
GRANT UPDATE (scopes, team_ids, last_used_at, revoked_at, updated_at) ON oauth_grants TO draqen_app;
GRANT DELETE ON oauth_grants TO draqen_app;
GRANT SELECT (workspace_id, oauth_app_id, grantor_user_id, actor, audience, scopes, redirect_uri, code_challenge, code_challenge_method, expires_at, consumed_at, created_at, id) ON oauth_auth_codes TO draqen_app;
GRANT INSERT ON oauth_auth_codes TO draqen_app;
GRANT UPDATE (consumed_at) ON oauth_auth_codes TO draqen_app;
GRANT DELETE ON oauth_auth_codes TO draqen_app;
GRANT SELECT (id, workspace_id, grant_id, kind, expires_at, revoked_at, rotated_to_id, last_used_at, ip, user_agent, created_at) ON oauth_tokens TO draqen_app;
GRANT INSERT ON oauth_tokens TO draqen_app;
GRANT UPDATE (revoked_at, rotated_to_id, last_used_at, ip, user_agent) ON oauth_tokens TO draqen_app;
GRANT DELETE ON oauth_tokens TO draqen_app;
GRANT SELECT (id, workspace_id, oauth_app_id, instance_client_id, audience, params, session_id, expires_at, consumed_at, created_at) ON oauth_auth_requests TO draqen_app;
GRANT INSERT ON oauth_auth_requests TO draqen_app;
GRANT UPDATE (session_id, consumed_at) ON oauth_auth_requests TO draqen_app;
GRANT DELETE ON oauth_auth_requests TO draqen_app;
