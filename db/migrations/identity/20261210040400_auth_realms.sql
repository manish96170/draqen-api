-- +module: identity
-- +phase: expand
-- Owner: F02 (F02-48, step 6, with the F01 tables of steps 20 and 22 in their final shape). auth_realms, auth_challenges, user_sessions,
-- session_refresh_tokens, auth_signing_keys and domain_join_rules (data-model 01 sections 3.5 to 3.8), plus instance_auth_realms (3.28), created here
-- because auth_challenges has a foreign key to it (the 3.28 text lists it with the instance tables; its file would otherwise follow auth_challenges).
-- auth_realms.secret_enc, session_refresh_tokens.token_hash and auth_challenges.code_hash are never readable by draqen_app: SELECT is a column list,
-- writes of the secret column belong to the key-wrap definer functions (OPEN, F01). auth_challenges has no grant at all (the authorizer reaches it through
-- definer functions of F01); auth_signing_keys, instance_auth_realms and local_credentials have none either (no role of the DEC-1 matrix is the auth role yet).
-- The user_sessions RESTRICTIVE per-user policy needs the app.is_admin GUC and is created in 20261210041500_rls_force.sql with the global-table policies.
-- user_sessions.realm_id uses ON DELETE SET NULL (realm_id) (PostgreSQL 15 syntax), because workspace_id is not null. domain_join_rules.realm_id has no foreign
-- key (docs ddl 01 has none), and customer_id waits for customers (F14-44).
-- +goose Up

CREATE TABLE instance_auth_realms (
  id uuid NOT NULL,
  name text NOT NULL,
  provider text NOT NULL CHECK (provider IN ('firebase', 'oidc', 'saml', 'local_bootstrap')),
  issuer text,
  audience text,
  config jsonb NOT NULL DEFAULT '{}'::jsonb CHECK (jsonb_typeof(config) = 'object'),
  secret_enc bytea,
  allowed_email_domains text[] NOT NULL DEFAULT '{}',
  require_email_verified boolean NOT NULL DEFAULT true,
  is_enabled boolean NOT NULL DEFAULT true,
  created_at timestamptz NOT NULL DEFAULT now(),
  updated_at timestamptz NOT NULL DEFAULT now(),
  PRIMARY KEY (id),
  CHECK (provider = 'local_bootstrap' OR (issuer IS NOT NULL AND audience IS NOT NULL))
);

CREATE TABLE auth_realms (
  id uuid NOT NULL,
  workspace_id uuid NOT NULL REFERENCES workspaces (id),
  name text NOT NULL,
  member_type text NOT NULL CHECK (member_type IN ('internal', 'customer', 'guest')),
  provider text NOT NULL CHECK (provider IN ('firebase', 'oidc', 'saml', 'local', 'magic_link')),
  issuer text,
  audience text,
  config jsonb NOT NULL DEFAULT '{}'::jsonb CHECK (jsonb_typeof(config) = 'object'),
  secret_enc bytea,
  verified_at timestamptz,
  allowed_email_domains text[] NOT NULL DEFAULT '{}',
  require_email_verified boolean NOT NULL DEFAULT true,
  is_default boolean NOT NULL DEFAULT false,
  is_enabled boolean NOT NULL DEFAULT true,
  last_tested_at timestamptz,
  last_test_ok boolean,
  created_at timestamptz NOT NULL DEFAULT now(),
  updated_at timestamptz NOT NULL DEFAULT now(),
  version int NOT NULL DEFAULT 1 CHECK (version >= 1),
  PRIMARY KEY (id),
  UNIQUE (workspace_id, id),
  CHECK (provider NOT IN ('firebase', 'oidc', 'saml') OR (issuer IS NOT NULL AND audience IS NOT NULL))
);
CREATE UNIQUE INDEX ux_auth_realms_name ON auth_realms (workspace_id, lower(name));
CREATE UNIQUE INDEX ux_auth_realms_provider ON auth_realms (workspace_id, provider, issuer, audience) WHERE provider IN ('firebase', 'oidc', 'saml');
CREATE UNIQUE INDEX ux_auth_realms_default ON auth_realms (workspace_id, member_type) WHERE is_default AND is_enabled;
CREATE INDEX ix_auth_realms_issuer ON auth_realms (issuer, audience) WHERE provider IN ('firebase', 'oidc', 'saml');
CREATE INDEX ix_auth_realms_login ON auth_realms (workspace_id, member_type) WHERE is_enabled;

CREATE TABLE auth_challenges (
  id uuid NOT NULL,
  workspace_id uuid,
  realm_id uuid,
  instance_realm_id uuid REFERENCES instance_auth_realms (id) ON DELETE CASCADE,
  email text CHECK (email = lower(email)),
  user_id uuid REFERENCES users (id),
  payload jsonb NOT NULL DEFAULT '{}'::jsonb CHECK (jsonb_typeof(payload) = 'object'),
  purpose text NOT NULL CHECK (purpose IN ('magic_link', 'email_otp', 'password_reset', 'saml_request', 'saml_assertion', 'oidc_state', 'mfa_login',
    'link_identity', 'invitation_redeem', 'totp_setup')),
  code_hash bytea NOT NULL,
  attempts smallint NOT NULL DEFAULT 0 CHECK (attempts >= 0),
  expires_at timestamptz NOT NULL,
  consumed_at timestamptz,
  ip inet,
  created_at timestamptz NOT NULL DEFAULT now(),
  PRIMARY KEY (id),
  UNIQUE (workspace_id, id),
  UNIQUE (code_hash),
  FOREIGN KEY (workspace_id, realm_id) REFERENCES auth_realms (workspace_id, id) ON DELETE CASCADE,
  CHECK ((realm_id IS NOT NULL AND workspace_id IS NOT NULL AND instance_realm_id IS NULL)
    OR (realm_id IS NULL AND workspace_id IS NULL AND instance_realm_id IS NOT NULL)),
  CHECK (email IS NOT NULL OR purpose IN ('saml_request', 'saml_assertion', 'oidc_state', 'mfa_login', 'link_identity', 'totp_setup'))
);
CREATE INDEX ix_auth_challenges_rate ON auth_challenges (workspace_id, email, purpose, created_at DESC);
CREATE INDEX ix_auth_challenges_expiry ON auth_challenges (expires_at);
CREATE INDEX ix_auth_challenges_realm_id ON auth_challenges (workspace_id, realm_id) WHERE realm_id IS NOT NULL;

CREATE TABLE user_sessions (
  id uuid NOT NULL,
  workspace_id uuid NOT NULL REFERENCES workspaces (id),
  user_id uuid NOT NULL,
  realm_id uuid,
  session_key bytea NOT NULL,
  client text NOT NULL DEFAULT 'web' CHECK (client IN ('web', 'embedded', 'pwa', 'cli', 'mcp')),
  user_agent text CHECK (char_length(user_agent) <= 300),
  ip inet,
  last_ip inet,
  auth_time timestamptz,
  last_seen_at timestamptz NOT NULL DEFAULT now(),
  sso_session_ref text,
  amr text[] NOT NULL DEFAULT '{}',
  mfa_verified_at timestamptz,
  provider text NOT NULL DEFAULT '',
  revoked_at timestamptz,
  revoked_by_id uuid REFERENCES users (id),
  created_at timestamptz NOT NULL DEFAULT now(),
  PRIMARY KEY (id),
  UNIQUE (workspace_id, id),
  UNIQUE (workspace_id, user_id, session_key),
  FOREIGN KEY (workspace_id, user_id) REFERENCES workspace_members (workspace_id, user_id),
  FOREIGN KEY (workspace_id, realm_id) REFERENCES auth_realms (workspace_id, id) ON DELETE SET NULL (realm_id)
);
CREATE INDEX ix_user_sessions_user ON user_sessions (workspace_id, user_id, last_seen_at DESC) WHERE revoked_at IS NULL;
CREATE INDEX ix_user_sessions_revoked ON user_sessions (workspace_id, session_key) WHERE revoked_at IS NOT NULL;
CREATE INDEX ix_user_sessions_seen ON user_sessions (last_seen_at);
CREATE INDEX ix_user_sessions_realm_id ON user_sessions (workspace_id, realm_id) WHERE realm_id IS NOT NULL;

CREATE TABLE session_refresh_tokens (
  id uuid NOT NULL,
  workspace_id uuid NOT NULL REFERENCES workspaces (id),
  session_id uuid NOT NULL,
  family_id uuid NOT NULL,
  token_hash bytea NOT NULL,
  expires_at timestamptz NOT NULL,
  used_at timestamptz,
  rotated_to_id uuid,
  revoked_at timestamptz,
  created_at timestamptz NOT NULL DEFAULT now(),
  PRIMARY KEY (id),
  UNIQUE (workspace_id, id),
  UNIQUE (token_hash),
  FOREIGN KEY (workspace_id, session_id) REFERENCES user_sessions (workspace_id, id) ON DELETE CASCADE
);
CREATE INDEX ix_session_refresh_tokens_session ON session_refresh_tokens (workspace_id, session_id);
CREATE INDEX ix_session_refresh_tokens_expiry ON session_refresh_tokens (expires_at);

CREATE TABLE auth_signing_keys (
  kid text NOT NULL,
  alg text NOT NULL DEFAULT 'EdDSA' CHECK (alg = 'EdDSA'),
  public_jwk jsonb NOT NULL,
  private_key_enc bytea,
  status text NOT NULL DEFAULT 'pending' CHECK (status IN ('pending', 'active', 'retiring', 'retired')),
  not_before timestamptz NOT NULL,
  retire_after timestamptz,
  created_at timestamptz NOT NULL DEFAULT now(),
  PRIMARY KEY (kid),
  CHECK ((status = 'retired') = (private_key_enc IS NULL))
);
CREATE UNIQUE INDEX ux_auth_signing_keys_active ON auth_signing_keys (status) WHERE status = 'active';

CREATE TABLE domain_join_rules (
  id uuid NOT NULL,
  workspace_id uuid NOT NULL REFERENCES workspaces (id),
  domain text NOT NULL CHECK (domain ~ '^[a-z0-9.-]+\.[a-z]{2,}$'),
  member_type text NOT NULL CHECK (member_type IN ('internal', 'customer')),
  customer_id uuid,
  role_id uuid NOT NULL,
  realm_id uuid,
  team_ids uuid[] NOT NULL DEFAULT '{}',
  mode text NOT NULL DEFAULT 'approval' CHECK (mode IN ('match_only', 'approval', 'auto_join')),
  create_contacts_from_email boolean NOT NULL DEFAULT true,
  verified_at timestamptz,
  verified_by_id uuid REFERENCES users (id),
  is_enabled boolean NOT NULL DEFAULT true,
  created_by_id uuid REFERENCES users (id),
  created_at timestamptz NOT NULL DEFAULT now(),
  updated_at timestamptz NOT NULL DEFAULT now(),
  PRIMARY KEY (id),
  UNIQUE (workspace_id, id),
  UNIQUE (workspace_id, domain, member_type),
  FOREIGN KEY (workspace_id, role_id, member_type) REFERENCES roles (workspace_id, id, member_type),
  CHECK ((member_type = 'customer') = (customer_id IS NOT NULL)),
  CHECK (mode <> 'auto_join' OR verified_at IS NOT NULL),
  CHECK (member_type <> 'internal' OR mode <> 'match_only')
);
CREATE UNIQUE INDEX ux_domain_join_rules_customer ON domain_join_rules (workspace_id, domain) WHERE member_type = 'customer';
CREATE INDEX ix_domain_join_rules_customer ON domain_join_rules (workspace_id, customer_id) WHERE customer_id IS NOT NULL;
CREATE INDEX ix_domain_join_rules_role_id ON domain_join_rules (workspace_id, role_id);

CREATE TRIGGER touch_updated_at BEFORE UPDATE ON instance_auth_realms FOR EACH ROW EXECUTE FUNCTION identity.touch_updated_at();
CREATE TRIGGER touch_updated_at BEFORE UPDATE ON auth_realms FOR EACH ROW EXECUTE FUNCTION identity.touch_updated_at();
CREATE TRIGGER touch_updated_at BEFORE UPDATE ON domain_join_rules FOR EACH ROW EXECUTE FUNCTION identity.touch_updated_at();

REVOKE ALL ON instance_auth_realms, auth_challenges, auth_signing_keys, auth_realms, user_sessions, session_refresh_tokens, domain_join_rules FROM PUBLIC;
ALTER TABLE auth_challenges ENABLE ROW LEVEL SECURITY;
ALTER TABLE auth_challenges FORCE ROW LEVEL SECURITY;
CREATE POLICY ws_isolation ON auth_challenges USING (workspace_id = nullif(current_setting('app.workspace_id', true), '')::uuid) WITH CHECK (workspace_id = nullif(current_setting('app.workspace_id', true), '')::uuid);
ALTER TABLE auth_realms ENABLE ROW LEVEL SECURITY;
ALTER TABLE auth_realms FORCE ROW LEVEL SECURITY;
CREATE POLICY ws_isolation ON auth_realms USING (workspace_id = nullif(current_setting('app.workspace_id', true), '')::uuid) WITH CHECK (workspace_id = nullif(current_setting('app.workspace_id', true), '')::uuid);
ALTER TABLE user_sessions ENABLE ROW LEVEL SECURITY;
ALTER TABLE user_sessions FORCE ROW LEVEL SECURITY;
CREATE POLICY ws_isolation ON user_sessions USING (workspace_id = nullif(current_setting('app.workspace_id', true), '')::uuid) WITH CHECK (workspace_id = nullif(current_setting('app.workspace_id', true), '')::uuid);
ALTER TABLE session_refresh_tokens ENABLE ROW LEVEL SECURITY;
ALTER TABLE session_refresh_tokens FORCE ROW LEVEL SECURITY;
CREATE POLICY ws_isolation ON session_refresh_tokens USING (workspace_id = nullif(current_setting('app.workspace_id', true), '')::uuid) WITH CHECK (workspace_id = nullif(current_setting('app.workspace_id', true), '')::uuid);
ALTER TABLE domain_join_rules ENABLE ROW LEVEL SECURITY;
ALTER TABLE domain_join_rules FORCE ROW LEVEL SECURITY;
CREATE POLICY ws_isolation ON domain_join_rules USING (workspace_id = nullif(current_setting('app.workspace_id', true), '')::uuid) WITH CHECK (workspace_id = nullif(current_setting('app.workspace_id', true), '')::uuid);
GRANT SELECT (id, workspace_id, name, member_type, provider, issuer, audience, config, verified_at, allowed_email_domains, require_email_verified,
  is_default, is_enabled, last_tested_at, last_test_ok, created_at, updated_at, version) ON auth_realms TO draqen_app;
GRANT INSERT (id, workspace_id, name, member_type, provider, issuer, audience, config, verified_at, allowed_email_domains, require_email_verified,
  is_default, is_enabled, last_tested_at, last_test_ok, created_at, updated_at, version) ON auth_realms TO draqen_app;
GRANT UPDATE (id, workspace_id, name, member_type, provider, issuer, audience, config, verified_at, allowed_email_domains, require_email_verified,
  is_default, is_enabled, last_tested_at, last_test_ok, created_at, updated_at, version) ON auth_realms TO draqen_app;
GRANT DELETE ON auth_realms TO draqen_app;
GRANT SELECT (id, workspace_id, user_id, realm_id, session_key, client, user_agent, ip, last_ip, auth_time, last_seen_at, sso_session_ref, amr,
  mfa_verified_at, provider, revoked_at, revoked_by_id, created_at) ON user_sessions TO draqen_app;
GRANT INSERT (id, workspace_id, user_id, realm_id, session_key, client, user_agent, ip, last_ip, auth_time, last_seen_at, sso_session_ref, amr,
  mfa_verified_at, provider, revoked_at, revoked_by_id, created_at) ON user_sessions TO draqen_app;
GRANT UPDATE (id, workspace_id, user_id, realm_id, session_key, client, user_agent, ip, last_ip, auth_time, last_seen_at, sso_session_ref, amr,
  mfa_verified_at, provider, revoked_at, revoked_by_id, created_at) ON user_sessions TO draqen_app;
GRANT DELETE ON user_sessions TO draqen_app;
GRANT SELECT (id, workspace_id, session_id, family_id, expires_at, used_at, rotated_to_id, revoked_at, created_at) ON session_refresh_tokens TO draqen_app;
GRANT INSERT (id, workspace_id, session_id, family_id, token_hash, expires_at, used_at, rotated_to_id, revoked_at, created_at) ON session_refresh_tokens TO draqen_app;
GRANT UPDATE (id, workspace_id, session_id, family_id, expires_at, used_at, rotated_to_id, revoked_at, created_at) ON session_refresh_tokens TO draqen_app;
GRANT DELETE ON session_refresh_tokens TO draqen_app;
GRANT SELECT (id, workspace_id, domain, member_type, customer_id, role_id, realm_id, team_ids, mode, create_contacts_from_email, verified_at,
  verified_by_id, is_enabled, created_by_id, created_at, updated_at) ON domain_join_rules TO draqen_app;
GRANT INSERT (id, workspace_id, domain, member_type, customer_id, role_id, realm_id, team_ids, mode, create_contacts_from_email, verified_at,
  verified_by_id, is_enabled, created_by_id, created_at, updated_at) ON domain_join_rules TO draqen_app;
GRANT UPDATE (id, workspace_id, domain, member_type, customer_id, role_id, realm_id, team_ids, mode, create_contacts_from_email, verified_at,
  verified_by_id, is_enabled, created_by_id, created_at, updated_at) ON domain_join_rules TO draqen_app;
GRANT DELETE ON domain_join_rules TO draqen_app;
