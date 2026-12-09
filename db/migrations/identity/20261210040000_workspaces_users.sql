-- +module: identity
-- +phase: expand
-- Owner: F02 (F02-48, step 2 of data-model 01 section 9). users, workspaces, auth_identities and local_credentials as 01 sections 3.1 to 3.4 define them.
-- Module identity, lane B hour band 04 (docs/build/BASE-MIGRATIONS-DESIGN.md section 6): the base files run at minutes 00 to 16 of 20261210 04h.
-- Deviations from the data model, all open questions of the PR: (1) citext is not installed by any migration, so the case-insensitive columns (email,
-- slug, domain, team key) are text with a CHECK that the stored value is normalised (lower or upper case); callers normalise before writing.
-- (2) ids have no default (callers supply UUIDv7), as in the platform files. (3) workspaces.roles_epoch and workspace_members.authz_epoch (3.1, 3.9) are NOT
-- created: the as-built epochs live in the platform table authz_epochs (F00-U66) and the guard of tests/roles forbids a second source on the identity tables.
-- Global tables (users, auth_identities, workspaces) carry no workspace_id: ENABLE and FORCE RLS is set here, so they fail closed, and the membership based
-- policies are created by 20261210041500_rls_force.sql once workspace_members exists. local_credentials has no policy and no grant: only the auth role
-- (not part of the DEC-1 matrix yet, so nothing is granted) reaches it. draqen_app reads users and edits only its own profile columns under RLS;
-- creation, claim and merge of users are service functions (definer, F01) and are not part of this unit.
-- +goose Up

CREATE TABLE users (
  id uuid NOT NULL,
  kind text NOT NULL DEFAULT 'human' CHECK (kind IN ('human', 'app')),
  email text CHECK (email = lower(email)),
  email_verified_at timestamptz,
  name text NOT NULL CHECK (char_length(name) BETWEEN 1 AND 120),
  avatar_url text,
  claimed_at timestamptz,
  status text NOT NULL DEFAULT 'active' CHECK (status IN ('active', 'invited', 'suspended', 'deactivated', 'placeholder', 'stub')),
  is_instance_admin boolean NOT NULL DEFAULT false,
  merged_into_user_id uuid REFERENCES users (id),
  last_seen_at timestamptz,
  created_at timestamptz NOT NULL DEFAULT now(),
  updated_at timestamptz NOT NULL DEFAULT now(),
  PRIMARY KEY (id),
  CHECK (kind = 'app' OR status = 'placeholder' OR email IS NOT NULL),
  CHECK (kind = 'human' OR status IN ('active', 'deactivated')),
  CHECK (claimed_at IS NOT NULL OR status IN ('placeholder', 'stub', 'invited', 'deactivated')),
  CHECK (merged_into_user_id IS NULL OR merged_into_user_id <> id)
);
CREATE UNIQUE INDEX ux_users_email ON users (email) WHERE email IS NOT NULL;
CREATE INDEX ix_users_merged_into ON users (merged_into_user_id) WHERE merged_into_user_id IS NOT NULL;
CREATE INDEX ix_users_unclaimed ON users (status) WHERE status IN ('placeholder', 'stub');

CREATE TABLE workspaces (
  id uuid NOT NULL,
  slug text NOT NULL CHECK (slug ~ '^[a-z0-9][a-z0-9-]{1,38}$'),
  name text NOT NULL CHECK (char_length(name) BETWEEN 1 AND 80),
  status text NOT NULL DEFAULT 'active' CHECK (status IN ('active', 'suspended', 'pending_deletion', 'deleted')),
  mode text NOT NULL DEFAULT 'single_company' CHECK (mode IN ('single_company', 'cross_company')),
  security_policy jsonb NOT NULL DEFAULT '{"v": 1, "require_2fa": {"internal": false, "customer": false, "guest": false}, "allowed_providers": {"internal": ["firebase", "oidc", "saml", "local"], "customer": ["firebase", "oidc", "saml", "magic_link", "local"], "guest": ["magic_link", "firebase"]}, "sso_required_domains": [], "session_max_age_s": 2592000, "ip_allowlist": {"enabled": false, "cidrs": [], "apply_to": ["internal"]}, "guest_invites": {"enabled": true, "max_days": 90}, "customer_self_signup": {"enabled": false}, "api_key_policy": {"allowed_scopes": ["read", "write", "admin"], "require_expiry": false, "max_expiry_days": 365, "personal_keys_enabled": true, "allow_key_minting_via_api": false}, "oauth_policy": {"require_admin_approval": true, "app_creation": "admins", "first_party_enabled": true}, "webhook_policy": {"allow_internal_optin": true, "allow_webhook_create_via_api": false}, "customer_admin_policy": {"can_invite": true, "can_grant_admin": false, "max_pending_invites": 50, "max_invites_per_day": 100, "max_members": null, "can_approve_domain_joins": true}, "bulk_invite": {"max_rows": 500}, "access_requests": {"enabled": true}, "elevation": {"enabled": true, "max_duration_s": 86400, "require_reason": true, "eligible": []}, "view_as": {"enabled": true, "max_ttl_s": 3600}, "placeholder_claim": "auto_verified_email", "access_review": {"cadence_days": 90, "inactive_after_days": 60, "reviewer_role_keys": ["owner"]}}'::jsonb CHECK (jsonb_typeof(security_policy) = 'object'),
  suspended_reason text CHECK (suspended_reason IN ('billing', 'abuse', 'admin', 'license')),
  suspended_at timestamptz,
  created_by_id uuid REFERENCES users (id),
  deleted_at timestamptz,
  created_at timestamptz NOT NULL DEFAULT now(),
  updated_at timestamptz NOT NULL DEFAULT now(),
  version int NOT NULL DEFAULT 1 CHECK (version >= 1),
  PRIMARY KEY (id),
  UNIQUE (slug),
  CHECK (status <> 'suspended' OR suspended_reason IS NOT NULL)
);
CREATE INDEX ix_workspaces_status ON workspaces (status) WHERE status <> 'active';

CREATE TABLE auth_identities (
  id uuid NOT NULL,
  user_id uuid NOT NULL REFERENCES users (id) ON DELETE CASCADE,
  provider text NOT NULL CHECK (provider IN ('firebase', 'oidc', 'saml', 'local', 'magic_link')),
  issuer text NOT NULL,
  subject text NOT NULL,
  email_at_provider text CHECK (email_at_provider = lower(email_at_provider)),
  claims jsonb NOT NULL DEFAULT '{}'::jsonb CHECK (jsonb_typeof(claims) = 'object'),
  last_login_at timestamptz,
  created_at timestamptz NOT NULL DEFAULT now(),
  updated_at timestamptz NOT NULL DEFAULT now(),
  PRIMARY KEY (id),
  UNIQUE (provider, issuer, subject)
);
CREATE INDEX ix_auth_identities_user_id ON auth_identities (user_id);

CREATE TABLE local_credentials (
  user_id uuid NOT NULL REFERENCES users (id) ON DELETE CASCADE,
  password_hash text NOT NULL,
  password_updated_at timestamptz NOT NULL DEFAULT now(),
  totp_secret_enc bytea,
  totp_enabled_at timestamptz,
  recovery_codes_hash text[] NOT NULL DEFAULT '{}',
  failed_attempts int NOT NULL DEFAULT 0 CHECK (failed_attempts >= 0),
  totp_last_step bigint,
  locked_until timestamptz,
  created_at timestamptz NOT NULL DEFAULT now(),
  updated_at timestamptz NOT NULL DEFAULT now(),
  PRIMARY KEY (user_id)
);

CREATE SCHEMA IF NOT EXISTS identity;
GRANT USAGE ON SCHEMA identity TO draqen_app, draqen_worker;

CREATE FUNCTION identity.touch_updated_at() RETURNS trigger LANGUAGE plpgsql SET search_path = pg_catalog AS $f$
BEGIN
  NEW.updated_at := now();
  RETURN NEW;
END
$f$;

CREATE FUNCTION identity.user_status_transition() RETURNS trigger LANGUAGE plpgsql SET search_path = pg_catalog AS $f$
BEGIN
  IF NEW.status = OLD.status THEN
    RETURN NEW;
  END IF;
  IF (OLD.status IN ('invited', 'placeholder', 'stub') AND NEW.status = 'active')
    OR (OLD.status = 'active' AND NEW.status IN ('suspended', 'deactivated'))
    OR (OLD.status IN ('suspended', 'deactivated') AND NEW.status = 'active')
    OR (OLD.status IN ('placeholder', 'stub') AND NEW.status = 'deactivated') THEN
    RETURN NEW;
  END IF;
  RAISE EXCEPTION 'users.status cannot change from % to %', OLD.status, NEW.status USING ERRCODE = '23514';
END
$f$;

REVOKE ALL ON FUNCTION identity.touch_updated_at(), identity.user_status_transition() FROM PUBLIC;
CREATE TRIGGER trg_user_status_transition BEFORE UPDATE OF status ON users FOR EACH ROW EXECUTE FUNCTION identity.user_status_transition();
CREATE TRIGGER touch_updated_at BEFORE UPDATE ON users FOR EACH ROW EXECUTE FUNCTION identity.touch_updated_at();
CREATE TRIGGER touch_updated_at BEFORE UPDATE ON workspaces FOR EACH ROW EXECUTE FUNCTION identity.touch_updated_at();
CREATE TRIGGER touch_updated_at BEFORE UPDATE ON auth_identities FOR EACH ROW EXECUTE FUNCTION identity.touch_updated_at();
CREATE TRIGGER touch_updated_at BEFORE UPDATE ON local_credentials FOR EACH ROW EXECUTE FUNCTION identity.touch_updated_at();
REVOKE ALL ON users, workspaces, auth_identities, local_credentials FROM PUBLIC;
ALTER TABLE users ENABLE ROW LEVEL SECURITY;
ALTER TABLE users FORCE ROW LEVEL SECURITY;
ALTER TABLE workspaces ENABLE ROW LEVEL SECURITY;
ALTER TABLE workspaces FORCE ROW LEVEL SECURITY;
ALTER TABLE auth_identities ENABLE ROW LEVEL SECURITY;
ALTER TABLE auth_identities FORCE ROW LEVEL SECURITY;
ALTER TABLE local_credentials ENABLE ROW LEVEL SECURITY;
ALTER TABLE local_credentials FORCE ROW LEVEL SECURITY;

GRANT SELECT ON users TO draqen_app;
GRANT UPDATE (name, avatar_url, last_seen_at, updated_at) ON users TO draqen_app;
GRANT SELECT ON workspaces TO draqen_app;
GRANT UPDATE (name, security_policy, version, updated_at) ON workspaces TO draqen_app;
GRANT SELECT (id, user_id, provider, issuer, subject, email_at_provider, claims, last_login_at, created_at, updated_at) ON auth_identities TO draqen_app;
