-- +module: identity
-- +phase: expand
-- Owner: F02 (F02-48, step 11; F19 owns the service). oauth_apps, oauth_grants, oauth_auth_codes, oauth_tokens (data-model 01 section 3.22) and oauth_auth_requests
-- (3.22a), in the shape after the D-04 audience and the first-party client additions of F28: oauth_grants.oauth_app_id is nullable and
-- oauth_grants.instance_client_id references oauth_instance_clients, with CHECK (num_nonnulls(oauth_app_id, instance_client_id) = 1). oauth_instance_clients
-- (instance level, no workspace_id, no RLS, no grant: only the auth role reads it, which the DEC-1 matrix does not have yet) is described in 3.22a but is not in
-- schema.json; it is created here and seeded with the two public PKCE clients dqc_cli and dqc_mcp (loopback redirects only; the instance host callback of dqc_mcp
-- is written by the deploy, because the host is not known to a migration). oauth_auth_codes has no instance client column in 3.22: first-party clients cannot
-- use it as written (open question).
-- Hash columns (client_secret_hash, code_hash, token_hash, request_hash) are not readable by draqen_app; the token endpoint uses definer functions (F19).
-- oauth_apps.logo_file_id has no foreign key (files belong to module attachments). app_users.oauth_app_id gets its foreign key here: ON DELETE SET NULL (oauth_app_id).
-- +goose Up

CREATE TABLE oauth_instance_clients (
  client_id text NOT NULL,
  name text NOT NULL,
  redirect_uris text[] NOT NULL,
  scopes text[] NOT NULL,
  is_public_client boolean NOT NULL DEFAULT true,
  status text NOT NULL DEFAULT 'active' CHECK (status IN ('active', 'disabled')),
  created_at timestamptz NOT NULL DEFAULT now(),
  updated_at timestamptz NOT NULL DEFAULT now(),
  PRIMARY KEY (client_id)
);
INSERT INTO oauth_instance_clients (client_id, name, redirect_uris, scopes) VALUES
  ('dqc_cli', 'Draqen CLI', ARRAY['http://127.0.0.1:*/callback', 'http://localhost:*/callback'], ARRAY['read', 'write']),
  ('dqc_mcp', 'Draqen MCP client', ARRAY['http://127.0.0.1:*/callback', 'http://localhost:*/callback'], ARRAY['read', 'write']);

CREATE TABLE oauth_apps (
  id uuid NOT NULL,
  workspace_id uuid NOT NULL REFERENCES workspaces (id),
  client_id text NOT NULL,
  client_secret_hash bytea,
  name text NOT NULL,
  description text,
  developer_name text,
  logo_file_id uuid,
  redirect_uris text[] NOT NULL,
  scopes text[] NOT NULL DEFAULT '{read}',
  is_public_client boolean NOT NULL DEFAULT false,
  status text NOT NULL DEFAULT 'pending_approval' CHECK (status IN ('pending_approval', 'active', 'suspended', 'revoked')),
  approved_by_id uuid REFERENCES users (id),
  approved_at timestamptz,
  created_by_id uuid NOT NULL REFERENCES users (id),
  created_at timestamptz NOT NULL DEFAULT now(),
  updated_at timestamptz NOT NULL DEFAULT now(),
  version int NOT NULL DEFAULT 1 CHECK (version >= 1),
  PRIMARY KEY (id),
  UNIQUE (workspace_id, id),
  UNIQUE (client_id)
);
CREATE INDEX ix_oauth_apps_status ON oauth_apps (workspace_id, status);

CREATE TABLE oauth_grants (
  id uuid NOT NULL,
  workspace_id uuid NOT NULL REFERENCES workspaces (id),
  oauth_app_id uuid,
  instance_client_id text REFERENCES oauth_instance_clients (client_id),
  actor text NOT NULL CHECK (actor IN ('user', 'app')),
  grantor_user_id uuid NOT NULL REFERENCES users (id),
  acting_user_id uuid NOT NULL REFERENCES users (id),
  audience text NOT NULL DEFAULT 'api' CHECK (audience IN ('api', 'mcp')),
  scopes text[] NOT NULL,
  team_ids uuid[] NOT NULL DEFAULT '{}',
  last_used_at timestamptz,
  revoked_at timestamptz,
  created_at timestamptz NOT NULL DEFAULT now(),
  updated_at timestamptz NOT NULL DEFAULT now(),
  PRIMARY KEY (id),
  UNIQUE (workspace_id, id),
  FOREIGN KEY (workspace_id, oauth_app_id) REFERENCES oauth_apps (workspace_id, id),
  CHECK (num_nonnulls(oauth_app_id, instance_client_id) = 1)
);
CREATE UNIQUE INDEX ux_oauth_grants_live ON oauth_grants (workspace_id, coalesce(oauth_app_id::text, instance_client_id), grantor_user_id, actor, audience) WHERE revoked_at IS NULL;
CREATE INDEX ix_oauth_grants_app ON oauth_grants (workspace_id, oauth_app_id) WHERE revoked_at IS NULL;
CREATE INDEX ix_oauth_grants_grantor ON oauth_grants (workspace_id, grantor_user_id) WHERE revoked_at IS NULL;

CREATE TABLE oauth_auth_codes (
  workspace_id uuid NOT NULL REFERENCES workspaces (id),
  code_hash bytea NOT NULL,
  id uuid NOT NULL DEFAULT gen_random_uuid(),
  oauth_app_id uuid NOT NULL,
  grantor_user_id uuid NOT NULL REFERENCES users (id),
  actor text NOT NULL CHECK (actor IN ('user', 'app')),
  audience text NOT NULL DEFAULT 'api' CHECK (audience IN ('api', 'mcp')),
  scopes text[] NOT NULL,
  redirect_uri text NOT NULL,
  code_challenge text NOT NULL,
  code_challenge_method text NOT NULL DEFAULT 'S256' CHECK (code_challenge_method = 'S256'),
  expires_at timestamptz NOT NULL,
  consumed_at timestamptz,
  created_at timestamptz NOT NULL DEFAULT now(),
  PRIMARY KEY (code_hash),
  UNIQUE (workspace_id, id),
  FOREIGN KEY (workspace_id, oauth_app_id) REFERENCES oauth_apps (workspace_id, id)
);
CREATE INDEX ix_oauth_auth_codes_expiry ON oauth_auth_codes (expires_at);
CREATE INDEX ix_oauth_auth_codes_oauth_app_id ON oauth_auth_codes (workspace_id, oauth_app_id);

CREATE TABLE oauth_tokens (
  id uuid NOT NULL,
  workspace_id uuid NOT NULL REFERENCES workspaces (id),
  grant_id uuid NOT NULL,
  kind text NOT NULL CHECK (kind IN ('access', 'refresh')),
  token_hash bytea NOT NULL,
  expires_at timestamptz NOT NULL,
  revoked_at timestamptz,
  rotated_to_id uuid,
  last_used_at timestamptz,
  ip inet,
  user_agent text CHECK (char_length(user_agent) <= 300),
  created_at timestamptz NOT NULL DEFAULT now(),
  PRIMARY KEY (id),
  UNIQUE (workspace_id, id),
  UNIQUE (token_hash),
  FOREIGN KEY (workspace_id, grant_id) REFERENCES oauth_grants (workspace_id, id) ON DELETE CASCADE,
  FOREIGN KEY (workspace_id, rotated_to_id) REFERENCES oauth_tokens (workspace_id, id)
);
CREATE INDEX ix_oauth_tokens_grant ON oauth_tokens (workspace_id, grant_id) WHERE revoked_at IS NULL;
CREATE INDEX ix_oauth_tokens_expiry ON oauth_tokens (expires_at);
CREATE INDEX ix_oauth_tokens_rotated_to_id ON oauth_tokens (workspace_id, rotated_to_id) WHERE rotated_to_id IS NOT NULL;

CREATE TABLE oauth_auth_requests (
  id uuid NOT NULL,
  workspace_id uuid NOT NULL REFERENCES workspaces (id),
  request_hash bytea NOT NULL,
  oauth_app_id uuid,
  instance_client_id text REFERENCES oauth_instance_clients (client_id),
  audience text NOT NULL DEFAULT 'api' CHECK (audience IN ('api', 'mcp')),
  params jsonb NOT NULL,
  session_id uuid,
  expires_at timestamptz NOT NULL,
  consumed_at timestamptz,
  created_at timestamptz NOT NULL DEFAULT now(),
  PRIMARY KEY (id),
  UNIQUE (workspace_id, id),
  UNIQUE (request_hash),
  FOREIGN KEY (workspace_id, oauth_app_id) REFERENCES oauth_apps (workspace_id, id),
  FOREIGN KEY (workspace_id, session_id) REFERENCES user_sessions (workspace_id, id) ON DELETE CASCADE,
  CHECK (num_nonnulls(oauth_app_id, instance_client_id) = 1)
);
CREATE INDEX ix_oauth_auth_requests_expiry ON oauth_auth_requests (expires_at);

ALTER TABLE app_users ADD CONSTRAINT fk_app_users_oauth_app_id FOREIGN KEY (workspace_id, oauth_app_id) REFERENCES oauth_apps (workspace_id, id) ON DELETE SET NULL (oauth_app_id) NOT VALID;
ALTER TABLE app_users VALIDATE CONSTRAINT fk_app_users_oauth_app_id;

CREATE TRIGGER touch_updated_at BEFORE UPDATE ON oauth_instance_clients FOR EACH ROW EXECUTE FUNCTION identity.touch_updated_at();
REVOKE ALL ON oauth_instance_clients FROM PUBLIC;

REVOKE ALL ON oauth_apps, oauth_grants, oauth_auth_codes, oauth_tokens, oauth_auth_requests FROM PUBLIC;
ALTER TABLE oauth_apps ENABLE ROW LEVEL SECURITY;
ALTER TABLE oauth_apps FORCE ROW LEVEL SECURITY;
CREATE POLICY ws_isolation ON oauth_apps USING (workspace_id = nullif(current_setting('app.workspace_id', true), '')::uuid) WITH CHECK (workspace_id = nullif(current_setting('app.workspace_id', true), '')::uuid);
CREATE TRIGGER touch_updated_at BEFORE UPDATE ON oauth_apps FOR EACH ROW EXECUTE FUNCTION identity.touch_updated_at();
ALTER TABLE oauth_grants ENABLE ROW LEVEL SECURITY;
ALTER TABLE oauth_grants FORCE ROW LEVEL SECURITY;
CREATE POLICY ws_isolation ON oauth_grants USING (workspace_id = nullif(current_setting('app.workspace_id', true), '')::uuid) WITH CHECK (workspace_id = nullif(current_setting('app.workspace_id', true), '')::uuid);
CREATE TRIGGER touch_updated_at BEFORE UPDATE ON oauth_grants FOR EACH ROW EXECUTE FUNCTION identity.touch_updated_at();
ALTER TABLE oauth_auth_codes ENABLE ROW LEVEL SECURITY;
ALTER TABLE oauth_auth_codes FORCE ROW LEVEL SECURITY;
CREATE POLICY ws_isolation ON oauth_auth_codes USING (workspace_id = nullif(current_setting('app.workspace_id', true), '')::uuid) WITH CHECK (workspace_id = nullif(current_setting('app.workspace_id', true), '')::uuid);
ALTER TABLE oauth_tokens ENABLE ROW LEVEL SECURITY;
ALTER TABLE oauth_tokens FORCE ROW LEVEL SECURITY;
CREATE POLICY ws_isolation ON oauth_tokens USING (workspace_id = nullif(current_setting('app.workspace_id', true), '')::uuid) WITH CHECK (workspace_id = nullif(current_setting('app.workspace_id', true), '')::uuid);
ALTER TABLE oauth_auth_requests ENABLE ROW LEVEL SECURITY;
ALTER TABLE oauth_auth_requests FORCE ROW LEVEL SECURITY;
CREATE POLICY ws_isolation ON oauth_auth_requests USING (workspace_id = nullif(current_setting('app.workspace_id', true), '')::uuid) WITH CHECK (workspace_id = nullif(current_setting('app.workspace_id', true), '')::uuid);
GRANT SELECT (id, workspace_id, client_id, name, description, developer_name, logo_file_id, redirect_uris, scopes, is_public_client, status,
  approved_by_id, approved_at, created_by_id, created_at, updated_at, version) ON oauth_apps TO draqen_app;
GRANT INSERT (id, workspace_id, client_id, client_secret_hash, name, description, developer_name, logo_file_id, redirect_uris, scopes, is_public_client,
  status, approved_by_id, approved_at, created_by_id, created_at, updated_at, version) ON oauth_apps TO draqen_app;
GRANT UPDATE (id, workspace_id, client_id, name, description, developer_name, logo_file_id, redirect_uris, scopes, is_public_client, status,
  approved_by_id, approved_at, created_by_id, created_at, updated_at, version) ON oauth_apps TO draqen_app;
GRANT SELECT (id, workspace_id, oauth_app_id, instance_client_id, actor, grantor_user_id, acting_user_id, audience, scopes, team_ids, last_used_at,
  revoked_at, created_at, updated_at) ON oauth_grants TO draqen_app;
GRANT INSERT (id, workspace_id, oauth_app_id, instance_client_id, actor, grantor_user_id, acting_user_id, audience, scopes, team_ids, last_used_at,
  revoked_at, created_at, updated_at) ON oauth_grants TO draqen_app;
GRANT UPDATE (id, workspace_id, oauth_app_id, instance_client_id, actor, grantor_user_id, acting_user_id, audience, scopes, team_ids, last_used_at,
  revoked_at, created_at, updated_at) ON oauth_grants TO draqen_app;
GRANT DELETE ON oauth_grants TO draqen_app;
GRANT SELECT (workspace_id, id, oauth_app_id, grantor_user_id, actor, audience, scopes, redirect_uri, code_challenge, code_challenge_method, expires_at,
  consumed_at, created_at) ON oauth_auth_codes TO draqen_app;
GRANT INSERT (workspace_id, code_hash, id, oauth_app_id, grantor_user_id, actor, audience, scopes, redirect_uri, code_challenge, code_challenge_method,
  expires_at, consumed_at, created_at) ON oauth_auth_codes TO draqen_app;
GRANT UPDATE (workspace_id, id, oauth_app_id, grantor_user_id, actor, audience, scopes, redirect_uri, code_challenge, code_challenge_method, expires_at,
  consumed_at, created_at) ON oauth_auth_codes TO draqen_app;
GRANT DELETE ON oauth_auth_codes TO draqen_app;
GRANT SELECT (id, workspace_id, grant_id, kind, expires_at, revoked_at, rotated_to_id, last_used_at, ip, user_agent, created_at) ON oauth_tokens TO draqen_app;
GRANT INSERT (id, workspace_id, grant_id, kind, token_hash, expires_at, revoked_at, rotated_to_id, last_used_at, ip, user_agent, created_at) ON oauth_tokens TO draqen_app;
GRANT UPDATE (id, workspace_id, grant_id, kind, expires_at, revoked_at, rotated_to_id, last_used_at, ip, user_agent, created_at) ON oauth_tokens TO draqen_app;
GRANT DELETE ON oauth_tokens TO draqen_app;
GRANT SELECT (id, workspace_id, oauth_app_id, instance_client_id, audience, params, session_id, expires_at, consumed_at, created_at) ON oauth_auth_requests TO draqen_app;
GRANT INSERT (id, workspace_id, request_hash, oauth_app_id, instance_client_id, audience, params, session_id, expires_at, consumed_at, created_at) ON oauth_auth_requests TO draqen_app;
GRANT UPDATE (id, workspace_id, oauth_app_id, instance_client_id, audience, params, session_id, expires_at, consumed_at, created_at) ON oauth_auth_requests TO draqen_app;
GRANT DELETE ON oauth_auth_requests TO draqen_app;
