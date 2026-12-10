-- +module: identity
-- +phase: expand
-- Owner: F02 (F02-48, data-model 01 section 9 step 2). workspaces, users, auth_identities and local_credentials as 01 sections 3.1 to 3.4 define them, plus what
-- the whole module needs first: the extensions citext and pg_trgm (no earlier migration installs them; the gin trigram indexes come in the late index file), the
-- schema identity (trigger and helper functions of this module) and the trigger of users.status transitions.
-- users is created before workspaces (workspaces.created_by_id references it). RLS is ENABLED and FORCED here with no policy, so the tables are closed until the
-- membership policies of the rls_force file exist (those policies read workspace_members, which does not exist yet).
-- Roles: workspaces and users are read through RLS by draqen_app (profile and workspace edits as column grants); local_credentials has no grant for any runtime
-- role (readable only by the authentication functions of F01, which bring their own grants and policies); auth_identities is read-only for draqen_app. Inserting
-- users, workspaces and identities belongs to definer functions (identity.bootstrap_workspace, the provisioning path of F01) that this unit does not create.
-- workspaces.roles_epoch (3.1) and workspace_members.authz_epoch (3.9) are NOT created: the epochs live in the platform table authz_epochs (DEC-2, migration 20260101000610)
-- and a platform test forbids a second copy on the identity tables; the data model leaves the choice open (3.1.2 "As built"). OPEN item of the PR.
-- Defaults: ids and workspaces.security_policy have no DB default (the application supplies UUIDv7 and the seeded policy, 3.1.1 and 5.1); set_updated_at() is the
-- shared helper of the platform migrations.
-- +goose Up
CREATE EXTENSION IF NOT EXISTS citext;
CREATE EXTENSION IF NOT EXISTS pg_trgm;
CREATE SCHEMA IF NOT EXISTS identity;

CREATE TABLE users (
  id uuid NOT NULL,
  kind text NOT NULL DEFAULT 'human',
  email citext,
  email_verified_at timestamptz,
  name text NOT NULL,
  avatar_url text,
  claimed_at timestamptz,
  status text NOT NULL DEFAULT 'active',
  is_instance_admin boolean NOT NULL DEFAULT false,
  merged_into_user_id uuid,
  last_seen_at timestamptz,
  created_at timestamptz NOT NULL DEFAULT now(),
  updated_at timestamptz NOT NULL DEFAULT now(),
  PRIMARY KEY (id),
  CONSTRAINT fk_users_merged_into_user_id FOREIGN KEY (merged_into_user_id) REFERENCES users (id),
  CHECK (kind IN ('human', 'app')),
  CHECK (status IN ('active', 'invited', 'suspended', 'deactivated', 'placeholder', 'stub')),
  CHECK (char_length(name) BETWEEN 1 AND 120),
  CHECK (kind = 'app' OR status = 'placeholder' OR email IS NOT NULL),
  CHECK (kind = 'human' OR status IN ('active', 'deactivated')),
  CHECK (claimed_at IS NOT NULL OR status IN ('placeholder', 'stub', 'invited', 'deactivated')),
  CHECK (merged_into_user_id IS NULL OR merged_into_user_id <> id)
);
CREATE UNIQUE INDEX ux_users_email ON users (email) WHERE email IS NOT NULL;
CREATE INDEX ix_users_merged_into_user_id ON users (merged_into_user_id) WHERE merged_into_user_id IS NOT NULL;
CREATE INDEX ix_users_unclaimed ON users (status) WHERE status IN ('placeholder', 'stub');

CREATE TABLE workspaces (
  id uuid NOT NULL,
  slug citext NOT NULL,
  name text NOT NULL,
  status text NOT NULL DEFAULT 'active',
  mode text NOT NULL DEFAULT 'single_company',
  security_policy jsonb NOT NULL,
  suspended_reason text,
  suspended_at timestamptz,
  created_by_id uuid,
  deleted_at timestamptz,
  created_at timestamptz NOT NULL DEFAULT now(),
  updated_at timestamptz NOT NULL DEFAULT now(),
  version int NOT NULL DEFAULT 1,
  PRIMARY KEY (id),
  UNIQUE (slug),
  CONSTRAINT fk_workspaces_created_by_id FOREIGN KEY (created_by_id) REFERENCES users (id),
  CHECK (slug ~ '^[a-z0-9][a-z0-9-]{1,38}$'),
  CHECK (char_length(name) BETWEEN 1 AND 80),
  CHECK (status IN ('active', 'suspended', 'pending_deletion', 'deleted')),
  CHECK (mode IN ('single_company', 'cross_company')),
  CHECK (jsonb_typeof(security_policy) = 'object'),
  CHECK (suspended_reason IS NULL OR suspended_reason IN ('billing', 'abuse', 'admin', 'license')),
  CHECK (status <> 'suspended' OR suspended_reason IS NOT NULL),
  CHECK (version >= 1)
);
CREATE INDEX ix_workspaces_status ON workspaces (status) WHERE status <> 'active';

CREATE TABLE auth_identities (
  id uuid NOT NULL,
  user_id uuid NOT NULL,
  provider text NOT NULL,
  issuer text NOT NULL,
  subject text NOT NULL,
  email_at_provider citext,
  claims jsonb NOT NULL DEFAULT '{}',
  last_login_at timestamptz,
  created_at timestamptz NOT NULL DEFAULT now(),
  updated_at timestamptz NOT NULL DEFAULT now(),
  PRIMARY KEY (id),
  UNIQUE (provider, issuer, subject),
  CONSTRAINT fk_auth_identities_user_id FOREIGN KEY (user_id) REFERENCES users (id) ON DELETE CASCADE,
  CHECK (provider IN ('firebase', 'oidc', 'saml', 'local', 'magic_link'))
);
CREATE INDEX ix_auth_identities_user_id ON auth_identities (user_id);

CREATE TABLE local_credentials (
  user_id uuid NOT NULL,
  password_hash text NOT NULL,
  password_updated_at timestamptz NOT NULL DEFAULT now(),
  totp_secret_enc bytea,
  totp_enabled_at timestamptz,
  recovery_codes_hash text[] NOT NULL DEFAULT '{}',
  failed_attempts int NOT NULL DEFAULT 0,
  totp_last_step bigint,
  locked_until timestamptz,
  created_at timestamptz NOT NULL DEFAULT now(),
  updated_at timestamptz NOT NULL DEFAULT now(),
  PRIMARY KEY (user_id),
  CONSTRAINT fk_local_credentials_user_id FOREIGN KEY (user_id) REFERENCES users (id) ON DELETE CASCADE,
  CHECK (failed_attempts >= 0)
);

ALTER TABLE users ENABLE ROW LEVEL SECURITY;
ALTER TABLE users FORCE ROW LEVEL SECURITY;
ALTER TABLE workspaces ENABLE ROW LEVEL SECURITY;
ALTER TABLE workspaces FORCE ROW LEVEL SECURITY;
ALTER TABLE auth_identities ENABLE ROW LEVEL SECURITY;
ALTER TABLE auth_identities FORCE ROW LEVEL SECURITY;
ALTER TABLE local_credentials ENABLE ROW LEVEL SECURITY;
ALTER TABLE local_credentials FORCE ROW LEVEL SECURITY;

CREATE TRIGGER touch_updated_at BEFORE UPDATE ON users FOR EACH ROW EXECUTE FUNCTION set_updated_at();
CREATE TRIGGER touch_updated_at BEFORE UPDATE ON workspaces FOR EACH ROW EXECUTE FUNCTION set_updated_at();
CREATE TRIGGER touch_updated_at BEFORE UPDATE ON auth_identities FOR EACH ROW EXECUTE FUNCTION set_updated_at();
CREATE TRIGGER touch_updated_at BEFORE UPDATE ON local_credentials FOR EACH ROW EXECUTE FUNCTION set_updated_at();

CREATE FUNCTION identity.trg_user_status_transition() RETURNS trigger LANGUAGE plpgsql SET search_path = pg_catalog, public AS $f$
BEGIN
  IF NEW.status = OLD.status
    OR (OLD.status IN ('invited', 'placeholder', 'stub') AND NEW.status = 'active')
    OR (OLD.status = 'active' AND NEW.status IN ('suspended', 'deactivated'))
    OR (OLD.status IN ('suspended', 'deactivated') AND NEW.status = 'active')
    OR (OLD.status IN ('placeholder', 'stub') AND NEW.status = 'deactivated') THEN
    RETURN NEW;
  END IF;
  RAISE EXCEPTION 'users.status cannot change from % to %', OLD.status, NEW.status USING ERRCODE = '23514';
END
$f$;
CREATE TRIGGER trg_user_status_transition BEFORE UPDATE OF status ON users FOR EACH ROW EXECUTE FUNCTION identity.trg_user_status_transition();

REVOKE ALL ON users, workspaces, auth_identities, local_credentials FROM PUBLIC;
REVOKE ALL ON FUNCTION identity.trg_user_status_transition() FROM PUBLIC;
GRANT USAGE ON SCHEMA identity TO draqen_app, draqen_worker;
GRANT SELECT ON users TO draqen_app;
GRANT UPDATE (name, avatar_url, last_seen_at, updated_at) ON users TO draqen_app;
GRANT SELECT ON workspaces TO draqen_app;
GRANT UPDATE (name, security_policy, version, updated_at) ON workspaces TO draqen_app;
GRANT SELECT ON auth_identities TO draqen_app;
