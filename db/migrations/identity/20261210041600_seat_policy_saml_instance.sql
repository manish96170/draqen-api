-- +module: identity
-- +phase: expand
-- Owner: F02 (F02-48, data-model 01 section 9 step 18 and the later-tier tables of the manifest). saml_realm_config and saml_certificates (3.5.2), instance_admins,
-- instance_auth_realms and instance_sessions (3.28), organization_grants (P1), the foreign key auth_challenges.instance_realm_id -> instance_auth_realms, and the triggers
-- of these tables. The seat policy part of the step is already in the baseline: workspace_members.counts_as_seat is the generated column status = 'active' and its index is in
-- the late index file. NOT created (OPEN item of the PR): trg_member_seat_event and identity.seat_units (they need the outbox event contract), role draqen_instance (roles
-- are cluster objects of lane A), the P3 bootstrap columns of instance_admins and instance_recovery_links (migration 0029 is outside steps 2 to 18).
-- saml_realm_config has the natural key realm_id and no id: surrogate id with a gen_random_uuid() default, never read, for UNIQUE (workspace_id, id).
-- Decisions of this unit (OPEN in the PR): saml_realm_config.jit_default_role_id points at roles (workspace_id, id) (the table has no member_type column for the three-column key
-- of the data model); the saml_certificates check (use = 'idp') = (private_key_enc IS NULL) is relaxed for retired rows, because the rotation nulls the key of a retired
-- certificate (3.5.2); saml_realm_config for an instance realm (workspace_id NULL, 3.28) is not modelled because the schema has workspace_id NOT NULL and realm_id as primary key.
-- The instance tables (instance_admins, instance_auth_realms, instance_sessions) have RLS enabled and forced with no policy and no grant: closed until the instance role exists.
-- Triggers: a saml_realm_config belongs to a realm of provider 'saml'; users.is_instance_admin mirrors instance_admins (revoked_at IS NULL) and the last active instance admin
-- cannot be revoked or removed (deferred); an instance session belongs to an active instance admin; organization grants need cross_company mode and a team scope belongs to the
-- grantor organisation (issue and project scopes cannot be checked before their modules exist); organization_grants bumps the roles epoch (trg_bump_authz_version).
-- Grants: draqen_app reads and manages saml_realm_config, saml_certificates (never private_key_enc) and organization_grants under RLS.
-- +goose Up
CREATE TABLE saml_realm_config (
  realm_id uuid NOT NULL,
  workspace_id uuid NOT NULL,
  idp_entity_id text NOT NULL,
  idp_sso_url text NOT NULL,
  idp_sso_binding text NOT NULL DEFAULT 'redirect',
  idp_slo_url text,
  idp_metadata_url text,
  idp_metadata_xml text,
  sp_entity_id text NOT NULL,
  acs_url text NOT NULL,
  slo_url text,
  name_id_format text NOT NULL DEFAULT 'emailAddress',
  sign_authn_requests boolean NOT NULL DEFAULT true,
  want_assertions_signed boolean NOT NULL DEFAULT true,
  want_assertions_encrypted boolean NOT NULL DEFAULT false,
  force_authn boolean NOT NULL DEFAULT false,
  max_auth_age_s integer,
  clock_skew_s integer NOT NULL DEFAULT 120,
  jit_provisioning boolean NOT NULL DEFAULT true,
  jit_default_role_id uuid,
  attribute_map jsonb NOT NULL,
  group_role_map jsonb NOT NULL DEFAULT '[]',
  slo_enabled boolean NOT NULL DEFAULT false,
  metadata_refreshed_at timestamptz,
  created_at timestamptz NOT NULL DEFAULT now(),
  updated_at timestamptz NOT NULL DEFAULT now(),
  version int NOT NULL DEFAULT 1,
  id uuid NOT NULL DEFAULT gen_random_uuid(),
  PRIMARY KEY (realm_id),
  UNIQUE (workspace_id, id),
  UNIQUE (sp_entity_id),
  FOREIGN KEY (workspace_id) REFERENCES workspaces (id) ON DELETE CASCADE,
  FOREIGN KEY (workspace_id, realm_id) REFERENCES auth_realms (workspace_id, id) ON DELETE CASCADE,
  FOREIGN KEY (workspace_id, jit_default_role_id) REFERENCES roles (workspace_id, id),
  CHECK (idp_sso_binding IN ('redirect', 'post')),
  CHECK (name_id_format IN ('emailAddress', 'persistent', 'unspecified')),
  CHECK (want_assertions_signed),
  CHECK (clock_skew_s BETWEEN 0 AND 300),
  CHECK (version >= 1)
);
CREATE INDEX ix_saml_realm_config_role ON saml_realm_config (workspace_id, jit_default_role_id) WHERE jit_default_role_id IS NOT NULL;

CREATE TABLE saml_certificates (
  id uuid NOT NULL,
  workspace_id uuid NOT NULL,
  realm_id uuid NOT NULL,
  use text NOT NULL,
  status text NOT NULL DEFAULT 'active',
  cert_pem text NOT NULL,
  fingerprint_sha256 text NOT NULL,
  not_before timestamptz NOT NULL,
  not_after timestamptz NOT NULL,
  private_key_enc bytea,
  rotated_from_id uuid,
  created_by_id uuid,
  created_at timestamptz NOT NULL DEFAULT now(),
  updated_at timestamptz NOT NULL DEFAULT now(),
  PRIMARY KEY (id),
  UNIQUE (workspace_id, id),
  UNIQUE (realm_id, use, fingerprint_sha256),
  FOREIGN KEY (workspace_id) REFERENCES workspaces (id) ON DELETE CASCADE,
  FOREIGN KEY (workspace_id, realm_id) REFERENCES auth_realms (workspace_id, id),
  FOREIGN KEY (workspace_id, rotated_from_id) REFERENCES saml_certificates (workspace_id, id),
  CONSTRAINT fk_saml_certificates_created_by_id FOREIGN KEY (created_by_id) REFERENCES users (id),
  CHECK (use IN ('idp', 'sp_signing', 'sp_encryption')),
  CHECK (status IN ('pending', 'active', 'retiring', 'retired')),
  CHECK (status = 'retired' OR (use = 'idp') = (private_key_enc IS NULL)),
  CHECK (use <> 'idp' OR private_key_enc IS NULL)
);
CREATE UNIQUE INDEX ux_saml_certificates_active ON saml_certificates (realm_id, use) WHERE status = 'active' AND use <> 'idp';
CREATE INDEX ix_saml_certificates_login ON saml_certificates (realm_id, use, status);
CREATE INDEX ix_saml_certificates_expiry ON saml_certificates (not_after) WHERE status IN ('active', 'pending', 'retiring');
CREATE INDEX ix_saml_certificates_rotated_from ON saml_certificates (workspace_id, rotated_from_id) WHERE rotated_from_id IS NOT NULL;

CREATE TABLE instance_admins (
  user_id uuid NOT NULL,
  granted_by_id uuid,
  granted_at timestamptz NOT NULL DEFAULT now(),
  revoked_at timestamptz,
  mfa_required boolean NOT NULL DEFAULT true,
  created_at timestamptz NOT NULL DEFAULT now(),
  updated_at timestamptz NOT NULL DEFAULT now(),
  PRIMARY KEY (user_id),
  CONSTRAINT fk_instance_admins_user_id FOREIGN KEY (user_id) REFERENCES users (id),
  CONSTRAINT fk_instance_admins_granted_by_id FOREIGN KEY (granted_by_id) REFERENCES users (id)
);

CREATE TABLE instance_auth_realms (
  id uuid NOT NULL,
  name text NOT NULL,
  provider text NOT NULL,
  issuer text NOT NULL,
  audience text NOT NULL,
  config jsonb NOT NULL DEFAULT '{}',
  secret_enc bytea,
  allowed_email_domains text[] NOT NULL DEFAULT '{}',
  require_email_verified boolean NOT NULL DEFAULT true,
  is_enabled boolean NOT NULL DEFAULT true,
  created_at timestamptz NOT NULL DEFAULT now(),
  updated_at timestamptz NOT NULL DEFAULT now(),
  PRIMARY KEY (id),
  CHECK (provider IN ('firebase', 'oidc', 'saml'))
);

CREATE TABLE instance_sessions (
  id uuid NOT NULL,
  user_id uuid NOT NULL,
  realm_id uuid NOT NULL,
  session_key bytea NOT NULL,
  ip inet,
  user_agent text,
  auth_time timestamptz NOT NULL,
  expires_at timestamptz NOT NULL,
  absolute_expires_at timestamptz NOT NULL,
  revoked_at timestamptz,
  created_at timestamptz NOT NULL DEFAULT now(),
  PRIMARY KEY (id),
  UNIQUE (session_key),
  CONSTRAINT fk_instance_sessions_user_id FOREIGN KEY (user_id) REFERENCES users (id),
  CONSTRAINT fk_instance_sessions_realm_id FOREIGN KEY (realm_id) REFERENCES instance_auth_realms (id),
  CHECK (expires_at <= auth_time + interval '8 hours'),
  CHECK (absolute_expires_at <= auth_time + interval '24 hours')
);
CREATE INDEX ix_instance_sessions_user ON instance_sessions (user_id) WHERE revoked_at IS NULL;
CREATE INDEX ix_instance_sessions_expires_at ON instance_sessions (expires_at);

CREATE TABLE organization_grants (
  id uuid NOT NULL,
  workspace_id uuid NOT NULL,
  grantor_org_id uuid NOT NULL,
  grantee_org_id uuid NOT NULL,
  scope_type text NOT NULL,
  scope_id uuid NOT NULL,
  level text NOT NULL DEFAULT 'view',
  expires_at timestamptz NOT NULL DEFAULT now() + interval '90 days',
  granted_by_id uuid NOT NULL,
  note text,
  revoked_at timestamptz,
  revoked_by_id uuid,
  version int NOT NULL DEFAULT 1,
  created_at timestamptz NOT NULL DEFAULT now(),
  updated_at timestamptz NOT NULL DEFAULT now(),
  PRIMARY KEY (id),
  UNIQUE (workspace_id, id),
  FOREIGN KEY (workspace_id) REFERENCES workspaces (id) ON DELETE CASCADE,
  FOREIGN KEY (workspace_id, grantor_org_id) REFERENCES workspace_organizations (workspace_id, organization_id),
  FOREIGN KEY (workspace_id, grantee_org_id) REFERENCES workspace_organizations (workspace_id, organization_id),
  CONSTRAINT fk_organization_grants_granted_by_id FOREIGN KEY (granted_by_id) REFERENCES users (id),
  CONSTRAINT fk_organization_grants_revoked_by_id FOREIGN KEY (revoked_by_id) REFERENCES users (id),
  CHECK (grantee_org_id <> grantor_org_id),
  CHECK (scope_type IN ('issue', 'team', 'project')),
  CHECK (level IN ('view', 'comment')),
  CHECK (expires_at <= created_at + interval '365 days'),
  CHECK (note IS NULL OR char_length(note) <= 500),
  CHECK (version >= 1)
);
CREATE UNIQUE INDEX ux_organization_grants_live ON organization_grants (workspace_id, grantor_org_id, grantee_org_id, scope_type, scope_id) WHERE revoked_at IS NULL;
CREATE INDEX ix_organization_grants_grantee ON organization_grants (workspace_id, grantee_org_id) WHERE revoked_at IS NULL;
CREATE INDEX ix_organization_grants_grantor ON organization_grants (workspace_id, grantor_org_id) WHERE revoked_at IS NULL;
CREATE INDEX ix_organization_grants_scope ON organization_grants (workspace_id, scope_type, scope_id) WHERE revoked_at IS NULL;
CREATE INDEX ix_organization_grants_expiry ON organization_grants (expires_at) WHERE revoked_at IS NULL;
CREATE INDEX ix_organization_grants_scope_id ON organization_grants (workspace_id, scope_id);

ALTER TABLE auth_challenges ADD CONSTRAINT fk_auth_challenges_instance_realm_id FOREIGN KEY (instance_realm_id) REFERENCES instance_auth_realms (id) ON DELETE CASCADE NOT VALID;
ALTER TABLE auth_challenges VALIDATE CONSTRAINT fk_auth_challenges_instance_realm_id;

ALTER TABLE saml_realm_config ENABLE ROW LEVEL SECURITY;
ALTER TABLE saml_realm_config FORCE ROW LEVEL SECURITY;
CREATE POLICY ws_isolation ON saml_realm_config USING (workspace_id = nullif(current_setting('app.workspace_id', true), '')::uuid) WITH CHECK (workspace_id = nullif(current_setting('app.workspace_id', true), '')::uuid);
ALTER TABLE saml_certificates ENABLE ROW LEVEL SECURITY;
ALTER TABLE saml_certificates FORCE ROW LEVEL SECURITY;
CREATE POLICY ws_isolation ON saml_certificates USING (workspace_id = nullif(current_setting('app.workspace_id', true), '')::uuid) WITH CHECK (workspace_id = nullif(current_setting('app.workspace_id', true), '')::uuid);
ALTER TABLE organization_grants ENABLE ROW LEVEL SECURITY;
ALTER TABLE organization_grants FORCE ROW LEVEL SECURITY;
CREATE POLICY ws_isolation ON organization_grants USING (workspace_id = nullif(current_setting('app.workspace_id', true), '')::uuid) WITH CHECK (workspace_id = nullif(current_setting('app.workspace_id', true), '')::uuid);
ALTER TABLE instance_admins ENABLE ROW LEVEL SECURITY;
ALTER TABLE instance_admins FORCE ROW LEVEL SECURITY;
ALTER TABLE instance_auth_realms ENABLE ROW LEVEL SECURITY;
ALTER TABLE instance_auth_realms FORCE ROW LEVEL SECURITY;
ALTER TABLE instance_sessions ENABLE ROW LEVEL SECURITY;
ALTER TABLE instance_sessions FORCE ROW LEVEL SECURITY;
CREATE TRIGGER touch_updated_at BEFORE UPDATE ON saml_realm_config FOR EACH ROW EXECUTE FUNCTION set_updated_at();
CREATE TRIGGER touch_updated_at BEFORE UPDATE ON saml_certificates FOR EACH ROW EXECUTE FUNCTION set_updated_at();
CREATE TRIGGER touch_updated_at BEFORE UPDATE ON instance_admins FOR EACH ROW EXECUTE FUNCTION set_updated_at();
CREATE TRIGGER touch_updated_at BEFORE UPDATE ON instance_auth_realms FOR EACH ROW EXECUTE FUNCTION set_updated_at();
CREATE TRIGGER touch_updated_at BEFORE UPDATE ON organization_grants FOR EACH ROW EXECUTE FUNCTION set_updated_at();

CREATE FUNCTION identity.trg_saml_config_provider() RETURNS trigger LANGUAGE plpgsql SET search_path = pg_catalog, public AS $f$
BEGIN
  IF NEW.workspace_id IS NULL THEN
    RETURN NEW;
  END IF;
  IF NOT EXISTS (SELECT 1 FROM public.auth_realms r WHERE r.workspace_id = NEW.workspace_id AND r.id = NEW.realm_id AND r.provider = 'saml') THEN
    RAISE EXCEPTION 'a SAML configuration belongs to a realm of provider saml' USING ERRCODE = '23514';
  END IF;
  RETURN NEW;
END
$f$;
CREATE TRIGGER trg_saml_config_provider BEFORE INSERT OR UPDATE OF realm_id ON saml_realm_config FOR EACH ROW EXECUTE FUNCTION identity.trg_saml_config_provider();

CREATE FUNCTION identity.trg_instance_admin_mirror() RETURNS trigger LANGUAGE plpgsql SET search_path = pg_catalog, public AS $f$
BEGIN
  IF TG_OP = 'DELETE' THEN
    UPDATE public.users SET is_instance_admin = false WHERE id = OLD.user_id;
  ELSE
    UPDATE public.users SET is_instance_admin = (NEW.revoked_at IS NULL) WHERE id = NEW.user_id;
  END IF;
  RETURN NULL;
END
$f$;
CREATE TRIGGER trg_instance_admin_mirror AFTER INSERT OR UPDATE OR DELETE ON instance_admins FOR EACH ROW EXECUTE FUNCTION identity.trg_instance_admin_mirror();

CREATE FUNCTION identity.trg_instance_admin_last() RETURNS trigger LANGUAGE plpgsql SET search_path = pg_catalog, public AS $f$
BEGIN
  IF NOT EXISTS (SELECT 1 FROM public.instance_admins a WHERE a.revoked_at IS NULL) THEN
    RAISE EXCEPTION 'at least one active instance admin must remain' USING ERRCODE = '23514';
  END IF;
  RETURN NULL;
END
$f$;
CREATE CONSTRAINT TRIGGER trg_instance_admin_last AFTER UPDATE OR DELETE ON instance_admins DEFERRABLE INITIALLY DEFERRED FOR EACH ROW WHEN (OLD.revoked_at IS NULL) EXECUTE FUNCTION identity.trg_instance_admin_last();

CREATE FUNCTION identity.trg_instance_session_admin() RETURNS trigger LANGUAGE plpgsql SET search_path = pg_catalog, public AS $f$
BEGIN
  IF NOT EXISTS (SELECT 1 FROM public.instance_admins a WHERE a.user_id = NEW.user_id AND a.revoked_at IS NULL) THEN
    RAISE EXCEPTION 'an instance session belongs to an active instance admin' USING ERRCODE = '23514';
  END IF;
  RETURN NEW;
END
$f$;
CREATE TRIGGER trg_instance_session_admin BEFORE INSERT OR UPDATE OF user_id ON instance_sessions FOR EACH ROW EXECUTE FUNCTION identity.trg_instance_session_admin();

CREATE FUNCTION identity.trg_org_grant_scope() RETURNS trigger LANGUAGE plpgsql SET search_path = pg_catalog, public AS $f$
BEGIN
  IF NEW.workspace_id IS NULL THEN
    RETURN NEW;
  END IF;
  IF NEW.scope_type = 'team' AND NOT EXISTS (SELECT 1 FROM public.teams t WHERE t.workspace_id = NEW.workspace_id AND t.id = NEW.scope_id AND t.organization_id = NEW.grantor_org_id) THEN
    RAISE EXCEPTION 'a team grant needs a team of the grantor organisation' USING ERRCODE = '23514';
  END IF;
  RETURN NEW;
END
$f$;
CREATE TRIGGER trg_org_grant_scope BEFORE INSERT OR UPDATE OF scope_type, scope_id, grantor_org_id ON organization_grants FOR EACH ROW EXECUTE FUNCTION identity.trg_org_grant_scope();
CREATE TRIGGER trg_org_grant_mode BEFORE INSERT ON organization_grants FOR EACH ROW EXECUTE FUNCTION identity.trg_org_requires_cross_company('grantor_org_id');
CREATE CONSTRAINT TRIGGER trg_bump_authz_version AFTER INSERT OR UPDATE OR DELETE ON organization_grants DEFERRABLE INITIALLY DEFERRED FOR EACH ROW EXECUTE FUNCTION identity.trg_bump_authz_version('roles');

REVOKE ALL ON saml_realm_config, saml_certificates, instance_admins, instance_auth_realms, instance_sessions, organization_grants FROM PUBLIC;
REVOKE ALL ON FUNCTION identity.trg_saml_config_provider(), identity.trg_instance_admin_mirror(), identity.trg_instance_admin_last(), identity.trg_instance_session_admin(), identity.trg_org_grant_scope() FROM PUBLIC;
GRANT SELECT ON saml_realm_config TO draqen_app;
GRANT INSERT ON saml_realm_config TO draqen_app;
GRANT UPDATE (idp_entity_id, idp_sso_url, idp_sso_binding, idp_slo_url, idp_metadata_url, idp_metadata_xml, sp_entity_id, acs_url, slo_url, name_id_format, sign_authn_requests, want_assertions_signed, want_assertions_encrypted, force_authn, max_auth_age_s, clock_skew_s, jit_provisioning, jit_default_role_id, attribute_map, group_role_map, slo_enabled, metadata_refreshed_at, version, updated_at) ON saml_realm_config TO draqen_app;
GRANT SELECT (id, workspace_id, realm_id, use, status, cert_pem, fingerprint_sha256, not_before, not_after, rotated_from_id, created_by_id, created_at, updated_at) ON saml_certificates TO draqen_app;
GRANT INSERT (id, workspace_id, realm_id, use, status, cert_pem, fingerprint_sha256, not_before, not_after, rotated_from_id, created_by_id, created_at, updated_at) ON saml_certificates TO draqen_app;
GRANT UPDATE (status, rotated_from_id, updated_at) ON saml_certificates TO draqen_app;
GRANT SELECT ON organization_grants TO draqen_app;
GRANT INSERT ON organization_grants TO draqen_app;
GRANT UPDATE (level, expires_at, note, revoked_at, revoked_by_id, version, updated_at) ON organization_grants TO draqen_app;
