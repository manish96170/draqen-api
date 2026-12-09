-- +module: identity
-- +phase: expand
-- Owner: F02 (F02-48, data-model 01 section 9 step 6, with the F01 auth support tables of step 20 folded in as the migration-order manifest does).
-- auth_realms (3.5), auth_challenges (3.6), user_sessions (3.7), session_refresh_tokens (3.6.1), auth_signing_keys (3.6.2) and domain_join_rules (3.8).
-- The pre-tenant definer functions of step 6 (auth.resolve_realm, authn.lookup_realm, auth.redeem_refresh, auth.redeem_invitation) are NOT created here (OPEN item of
-- the PR): their bodies belong to the F01 units that call them, and a definer function needs its own reviewed grant block and read policies.
-- Not created here: domain_join_rules.customer_id -> customers (module customers adds it NOT VALID, then VALIDATE); auth_challenges.instance_realm_id -> instance_auth_realms
-- (added by the seat_policy_saml_instance file, which creates that table).
-- Grants: a realm is disabled with is_enabled and never deleted by the app role (sessions, invitations and members point at it).
-- Secrets: draqen_app may INSERT the secret and hash columns (auth_realms.secret_enc is excluded: it is written only through a definer function, as 3.5 says) but cannot
-- SELECT them (column grants): secret_enc, auth_challenges.code_hash and session_refresh_tokens.token_hash. Tenant realms never set verified_at (3.5): column excluded.
-- auth_signing_keys is an instance table with no tenant policy and no runtime grant (RLS forced, no policy: closed until the authentication role of F01 adds its own).
-- user_sessions has a second, RESTRICTIVE policy (for the runtime roles draqen_app and draqen_worker, the owner is not narrowed): a member sees only own sessions unless the context says app.is_admin = '1' (3.7).
-- +goose Up
CREATE TABLE auth_realms (
  id uuid NOT NULL,
  workspace_id uuid NOT NULL,
  name text NOT NULL,
  member_type text NOT NULL,
  provider text NOT NULL,
  issuer text,
  audience text,
  config jsonb NOT NULL DEFAULT '{}',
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
  version int NOT NULL DEFAULT 1,
  PRIMARY KEY (id),
  UNIQUE (workspace_id, id),
  FOREIGN KEY (workspace_id) REFERENCES workspaces (id) ON DELETE CASCADE,
  CHECK (member_type IN ('internal', 'customer', 'guest')),
  CHECK (provider IN ('firebase', 'oidc', 'saml', 'local', 'magic_link')),
  CHECK (provider NOT IN ('firebase', 'oidc', 'saml') OR (issuer IS NOT NULL AND audience IS NOT NULL)),
  CHECK (version >= 1)
);
CREATE UNIQUE INDEX ux_auth_realms_name ON auth_realms (workspace_id, lower(name));
CREATE UNIQUE INDEX ux_auth_realms_issuer ON auth_realms (workspace_id, provider, issuer, audience) WHERE provider IN ('firebase', 'oidc', 'saml');
CREATE UNIQUE INDEX ux_auth_realms_default ON auth_realms (workspace_id, member_type) WHERE is_default AND is_enabled;
CREATE INDEX ix_auth_realms_issuer ON auth_realms (issuer, audience) WHERE provider IN ('firebase', 'oidc', 'saml');
CREATE INDEX ix_auth_realms_enabled ON auth_realms (workspace_id, member_type) WHERE is_enabled;

CREATE TABLE auth_challenges (
  id uuid NOT NULL,
  workspace_id uuid,
  realm_id uuid,
  instance_realm_id uuid,
  email citext,
  user_id uuid,
  payload jsonb NOT NULL DEFAULT '{}',
  purpose text NOT NULL,
  code_hash bytea NOT NULL,
  attempts smallint NOT NULL DEFAULT 0,
  expires_at timestamptz NOT NULL,
  consumed_at timestamptz,
  ip inet,
  created_at timestamptz NOT NULL DEFAULT now(),
  PRIMARY KEY (id),
  UNIQUE (workspace_id, id),
  UNIQUE (code_hash),
  FOREIGN KEY (workspace_id) REFERENCES workspaces (id) ON DELETE CASCADE,
  FOREIGN KEY (workspace_id, realm_id) REFERENCES auth_realms (workspace_id, id) ON DELETE CASCADE,
  CONSTRAINT fk_auth_challenges_user_id FOREIGN KEY (user_id) REFERENCES users (id),
  CHECK ((realm_id IS NOT NULL AND workspace_id IS NOT NULL AND instance_realm_id IS NULL) OR (realm_id IS NULL AND workspace_id IS NULL AND instance_realm_id IS NOT NULL)),
  CHECK (purpose IN ('magic_link', 'email_otp', 'password_reset', 'saml_request', 'saml_assertion', 'oidc_state', 'mfa_login', 'link_identity', 'invitation_redeem', 'totp_setup')),
  CHECK (email IS NOT NULL OR purpose IN ('saml_request', 'saml_assertion', 'oidc_state', 'mfa_login', 'link_identity', 'totp_setup')),
  CHECK (attempts >= 0)
);
CREATE INDEX ix_auth_challenges_rate ON auth_challenges (workspace_id, email, purpose, created_at DESC);
CREATE INDEX ix_auth_challenges_expires_at ON auth_challenges (expires_at);
CREATE INDEX ix_auth_challenges_realm_id ON auth_challenges (workspace_id, realm_id) WHERE realm_id IS NOT NULL;

CREATE TABLE user_sessions (
  id uuid NOT NULL,
  workspace_id uuid NOT NULL,
  user_id uuid NOT NULL,
  realm_id uuid,
  session_key bytea NOT NULL,
  client text NOT NULL DEFAULT 'web',
  user_agent text,
  ip inet,
  last_ip inet,
  auth_time timestamptz,
  last_seen_at timestamptz NOT NULL DEFAULT now(),
  sso_session_ref text,
  amr text[] NOT NULL DEFAULT '{}',
  mfa_verified_at timestamptz,
  provider text NOT NULL DEFAULT '',
  revoked_at timestamptz,
  revoked_by_id uuid,
  created_at timestamptz NOT NULL DEFAULT now(),
  PRIMARY KEY (id),
  UNIQUE (workspace_id, id),
  UNIQUE (workspace_id, user_id, session_key),
  FOREIGN KEY (workspace_id) REFERENCES workspaces (id) ON DELETE CASCADE,
  FOREIGN KEY (workspace_id, user_id) REFERENCES workspace_members (workspace_id, user_id),
  FOREIGN KEY (workspace_id, realm_id) REFERENCES auth_realms (workspace_id, id) ON DELETE SET NULL (realm_id),
  CONSTRAINT fk_user_sessions_revoked_by_id FOREIGN KEY (revoked_by_id) REFERENCES users (id),
  CHECK (client IN ('web', 'embedded', 'pwa', 'cli', 'mcp')),
  CHECK (provider IN ('', 'firebase', 'oidc', 'saml', 'local', 'magic_link', 'oauth'))
);
CREATE INDEX ix_user_sessions_mine ON user_sessions (workspace_id, user_id, last_seen_at DESC) WHERE revoked_at IS NULL;
CREATE INDEX ix_user_sessions_revoked ON user_sessions (workspace_id, session_key) WHERE revoked_at IS NOT NULL;
CREATE INDEX ix_user_sessions_last_seen_at ON user_sessions (last_seen_at);
CREATE INDEX ix_user_sessions_realm_id ON user_sessions (workspace_id, realm_id) WHERE realm_id IS NOT NULL;

CREATE TABLE session_refresh_tokens (
  id uuid NOT NULL,
  workspace_id uuid NOT NULL,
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
  FOREIGN KEY (workspace_id) REFERENCES workspaces (id) ON DELETE CASCADE,
  FOREIGN KEY (workspace_id, session_id) REFERENCES user_sessions (workspace_id, id) ON DELETE CASCADE
);
CREATE INDEX ix_session_refresh_tokens_session ON session_refresh_tokens (workspace_id, session_id);
CREATE INDEX ix_session_refresh_tokens_expires_at ON session_refresh_tokens (expires_at);

CREATE TABLE auth_signing_keys (
  kid text NOT NULL,
  alg text NOT NULL DEFAULT 'EdDSA',
  public_jwk jsonb NOT NULL,
  private_key_enc bytea,
  status text NOT NULL DEFAULT 'pending',
  not_before timestamptz NOT NULL,
  retire_after timestamptz,
  created_at timestamptz NOT NULL DEFAULT now(),
  PRIMARY KEY (kid),
  CHECK (alg = 'EdDSA'),
  CHECK (status IN ('pending', 'active', 'retiring', 'retired')),
  CHECK ((status = 'retired') = (private_key_enc IS NULL))
);
CREATE UNIQUE INDEX ux_auth_signing_keys_active ON auth_signing_keys (status) WHERE status = 'active';

CREATE TABLE domain_join_rules (
  id uuid NOT NULL,
  workspace_id uuid NOT NULL,
  domain citext NOT NULL,
  member_type text NOT NULL,
  customer_id uuid,
  role_id uuid NOT NULL,
  realm_id uuid,
  team_ids uuid[] NOT NULL DEFAULT '{}',
  mode text NOT NULL DEFAULT 'approval',
  create_contacts_from_email boolean NOT NULL DEFAULT true,
  verified_at timestamptz,
  verified_by_id uuid,
  is_enabled boolean NOT NULL DEFAULT true,
  created_by_id uuid,
  created_at timestamptz NOT NULL DEFAULT now(),
  updated_at timestamptz NOT NULL DEFAULT now(),
  PRIMARY KEY (id),
  UNIQUE (workspace_id, id),
  UNIQUE (workspace_id, domain, member_type),
  FOREIGN KEY (workspace_id) REFERENCES workspaces (id) ON DELETE CASCADE,
  FOREIGN KEY (workspace_id, role_id, member_type) REFERENCES roles (workspace_id, id, member_type),
  CONSTRAINT fk_domain_join_rules_created_by_id FOREIGN KEY (created_by_id) REFERENCES users (id),
  CONSTRAINT fk_domain_join_rules_verified_by_id FOREIGN KEY (verified_by_id) REFERENCES users (id),
  CHECK ((member_type = 'customer') = (customer_id IS NOT NULL)),
  CHECK (member_type IN ('internal', 'customer')),
  CHECK (mode IN ('match_only', 'approval', 'auto_join')),
  CHECK (mode <> 'auto_join' OR verified_at IS NOT NULL),
  CHECK (member_type <> 'internal' OR mode <> 'match_only'),
  CHECK (domain ~ '^[a-z0-9.-]+\.[a-z]{2,}$' AND domain::text = lower(domain::text))
);
CREATE UNIQUE INDEX ux_domain_join_rules_customer ON domain_join_rules (workspace_id, domain) WHERE member_type = 'customer';
CREATE INDEX ix_domain_join_rules_customer_id ON domain_join_rules (workspace_id, customer_id) WHERE customer_id IS NOT NULL;
CREATE INDEX ix_domain_join_rules_role_id ON domain_join_rules (workspace_id, role_id);

ALTER TABLE auth_realms ENABLE ROW LEVEL SECURITY;
ALTER TABLE auth_realms FORCE ROW LEVEL SECURITY;
CREATE POLICY ws_isolation ON auth_realms USING (workspace_id = nullif(current_setting('app.workspace_id', true), '')::uuid) WITH CHECK (workspace_id = nullif(current_setting('app.workspace_id', true), '')::uuid);
ALTER TABLE auth_challenges ENABLE ROW LEVEL SECURITY;
ALTER TABLE auth_challenges FORCE ROW LEVEL SECURITY;
CREATE POLICY ws_isolation ON auth_challenges USING (workspace_id = nullif(current_setting('app.workspace_id', true), '')::uuid) WITH CHECK (workspace_id = nullif(current_setting('app.workspace_id', true), '')::uuid);
ALTER TABLE user_sessions ENABLE ROW LEVEL SECURITY;
ALTER TABLE user_sessions FORCE ROW LEVEL SECURITY;
CREATE POLICY ws_isolation ON user_sessions USING (workspace_id = nullif(current_setting('app.workspace_id', true), '')::uuid) WITH CHECK (workspace_id = nullif(current_setting('app.workspace_id', true), '')::uuid);
CREATE POLICY own_or_admin ON user_sessions AS RESTRICTIVE FOR ALL TO draqen_app, draqen_worker USING (user_id = nullif(current_setting('app.user_id', true), '')::uuid OR current_setting('app.is_admin', true) = '1');
ALTER TABLE session_refresh_tokens ENABLE ROW LEVEL SECURITY;
ALTER TABLE session_refresh_tokens FORCE ROW LEVEL SECURITY;
CREATE POLICY ws_isolation ON session_refresh_tokens USING (workspace_id = nullif(current_setting('app.workspace_id', true), '')::uuid) WITH CHECK (workspace_id = nullif(current_setting('app.workspace_id', true), '')::uuid);
ALTER TABLE auth_signing_keys ENABLE ROW LEVEL SECURITY;
ALTER TABLE auth_signing_keys FORCE ROW LEVEL SECURITY;
ALTER TABLE domain_join_rules ENABLE ROW LEVEL SECURITY;
ALTER TABLE domain_join_rules FORCE ROW LEVEL SECURITY;
CREATE POLICY ws_isolation ON domain_join_rules USING (workspace_id = nullif(current_setting('app.workspace_id', true), '')::uuid) WITH CHECK (workspace_id = nullif(current_setting('app.workspace_id', true), '')::uuid);
CREATE TRIGGER touch_updated_at BEFORE UPDATE ON auth_realms FOR EACH ROW EXECUTE FUNCTION set_updated_at();
CREATE TRIGGER touch_updated_at BEFORE UPDATE ON domain_join_rules FOR EACH ROW EXECUTE FUNCTION set_updated_at();

REVOKE ALL ON auth_realms, auth_challenges, user_sessions, session_refresh_tokens, auth_signing_keys, domain_join_rules FROM PUBLIC;
GRANT SELECT (id, workspace_id, name, member_type, provider, issuer, audience, config, verified_at, allowed_email_domains, require_email_verified, is_default, is_enabled, last_tested_at, last_test_ok, created_at, updated_at, version) ON auth_realms TO draqen_app;
GRANT INSERT (id, workspace_id, name, member_type, provider, issuer, audience, config, allowed_email_domains, require_email_verified, is_default, is_enabled, last_tested_at, last_test_ok, created_at, updated_at, version) ON auth_realms TO draqen_app;
GRANT UPDATE (name, member_type, provider, issuer, audience, config, allowed_email_domains, require_email_verified, is_default, is_enabled, last_tested_at, last_test_ok, version, updated_at) ON auth_realms TO draqen_app;
GRANT SELECT (id, workspace_id, realm_id, instance_realm_id, email, user_id, payload, purpose, attempts, expires_at, consumed_at, ip, created_at) ON auth_challenges TO draqen_app;
GRANT INSERT ON auth_challenges TO draqen_app;
GRANT UPDATE (attempts, consumed_at) ON auth_challenges TO draqen_app;
GRANT DELETE ON auth_challenges TO draqen_app;
GRANT SELECT ON user_sessions TO draqen_app;
GRANT INSERT ON user_sessions TO draqen_app;
GRANT UPDATE (user_agent, last_ip, auth_time, last_seen_at, sso_session_ref, amr, mfa_verified_at, revoked_at, revoked_by_id) ON user_sessions TO draqen_app;
GRANT DELETE ON user_sessions TO draqen_app;
GRANT SELECT (id, workspace_id, session_id, family_id, expires_at, used_at, rotated_to_id, revoked_at, created_at) ON session_refresh_tokens TO draqen_app;
GRANT INSERT ON session_refresh_tokens TO draqen_app;
GRANT UPDATE (used_at, rotated_to_id, revoked_at) ON session_refresh_tokens TO draqen_app;
GRANT DELETE ON session_refresh_tokens TO draqen_app;
GRANT SELECT ON domain_join_rules TO draqen_app;
GRANT INSERT ON domain_join_rules TO draqen_app;
GRANT UPDATE (domain, customer_id, role_id, realm_id, team_ids, mode, create_contacts_from_email, verified_at, verified_by_id, is_enabled, updated_at) ON domain_join_rules TO draqen_app;
GRANT DELETE ON domain_join_rules TO draqen_app;
