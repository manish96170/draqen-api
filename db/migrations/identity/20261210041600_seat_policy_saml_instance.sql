-- +module: identity
-- +phase: expand
-- Owner: F02 (F02-48, step 18). saml_realm_config and saml_certificates (data-model 01 section 3.5.2), instance_admins with the P3 bootstrap columns (3.28) and
-- instance_sessions. user_sessions.sso_session_ref, the session amr columns and the generated counts_as_seat (status = 'active') are created in their final shape with
-- their tables, so the expand, backfill and swap of the plan is not needed on a fresh install, and auth_realms.provider already allows saml. NOT built here (owner
-- questions in the PR): identity.seat_units and trg_member_seat_event (they need billing.seat_policy(ws) and the seat.changed envelope, neither exists), and the P3 table
-- instance_recovery_links (not in schema.json, break-glass is off by default). saml_realm_config.workspace_id is null for an instance realm: the composite foreign key
-- then checks nothing and trg_saml_config_check requires an instance realm with provider saml (and, for a tenant row, a saml realm and a jit role of its member type).
-- saml_realm_config has no id in the model; it gets one with a default for the migrationlint rule. The instance tables have no RLS and no grant (instance and auth roles
-- of 4.5 are not in the DEC-1 matrix); the instance admin mirror writes users.is_instance_admin, a deprecated mirror column (3.2).
-- A deferred trigger keeps one active instance admin once the table has been used: an empty table (before the bootstrap hook) is allowed.
-- +goose Up

CREATE TABLE saml_realm_config (
  realm_id uuid NOT NULL,
  workspace_id uuid,
  id uuid NOT NULL DEFAULT gen_random_uuid(),
  idp_entity_id text NOT NULL,
  idp_sso_url text NOT NULL,
  idp_sso_binding text NOT NULL DEFAULT 'redirect' CHECK (idp_sso_binding IN ('redirect', 'post')),
  idp_slo_url text,
  idp_metadata_url text,
  idp_metadata_xml text,
  sp_entity_id text NOT NULL,
  acs_url text NOT NULL,
  slo_url text,
  name_id_format text NOT NULL DEFAULT 'emailAddress' CHECK (name_id_format IN ('emailAddress', 'persistent', 'unspecified')),
  sign_authn_requests boolean NOT NULL DEFAULT true,
  want_assertions_signed boolean NOT NULL DEFAULT true CHECK (want_assertions_signed),
  want_assertions_encrypted boolean NOT NULL DEFAULT false,
  force_authn boolean NOT NULL DEFAULT false,
  max_auth_age_s integer CHECK (max_auth_age_s > 0),
  clock_skew_s integer NOT NULL DEFAULT 120 CHECK (clock_skew_s BETWEEN 0 AND 300),
  jit_provisioning boolean NOT NULL DEFAULT true,
  jit_default_role_id uuid,
  attribute_map jsonb NOT NULL DEFAULT '{"v": 1, "email": "email", "name": "displayName", "first_name": "givenName", "last_name": "sn", "groups": "groups", "external_id": null}'::jsonb,
  group_role_map jsonb NOT NULL DEFAULT '[]'::jsonb CHECK (jsonb_typeof(group_role_map) = 'array'),
  slo_enabled boolean NOT NULL DEFAULT false,
  metadata_refreshed_at timestamptz,
  created_at timestamptz NOT NULL DEFAULT now(),
  updated_at timestamptz NOT NULL DEFAULT now(),
  version int NOT NULL DEFAULT 1 CHECK (version >= 1),
  PRIMARY KEY (realm_id),
  UNIQUE (workspace_id, id),
  UNIQUE (sp_entity_id),
  FOREIGN KEY (workspace_id, realm_id) REFERENCES auth_realms (workspace_id, id) ON DELETE CASCADE,
  FOREIGN KEY (workspace_id, jit_default_role_id) REFERENCES roles (workspace_id, id)
);
CREATE TABLE saml_certificates (
  id uuid NOT NULL,
  workspace_id uuid NOT NULL REFERENCES workspaces (id),
  realm_id uuid NOT NULL,
  use text NOT NULL CHECK (use IN ('idp', 'sp_signing', 'sp_encryption')),
  status text NOT NULL DEFAULT 'active' CHECK (status IN ('pending', 'active', 'retiring', 'retired')),
  cert_pem text NOT NULL,
  fingerprint_sha256 text NOT NULL,
  not_before timestamptz NOT NULL,
  not_after timestamptz NOT NULL,
  private_key_enc bytea,
  rotated_from_id uuid,
  created_by_id uuid REFERENCES users (id),
  created_at timestamptz NOT NULL DEFAULT now(),
  updated_at timestamptz NOT NULL DEFAULT now(),
  PRIMARY KEY (id),
  UNIQUE (workspace_id, id),
  UNIQUE (realm_id, use, fingerprint_sha256),
  FOREIGN KEY (workspace_id, realm_id) REFERENCES auth_realms (workspace_id, id) ON DELETE CASCADE,
  FOREIGN KEY (workspace_id, rotated_from_id) REFERENCES saml_certificates (workspace_id, id),
  CHECK ((use = 'idp') = (private_key_enc IS NULL)),
  CHECK (not_after > not_before)
);
CREATE UNIQUE INDEX ux_saml_certificates_signer ON saml_certificates (realm_id, use) WHERE status = 'active' AND use <> 'idp';
CREATE INDEX ix_saml_certificates_login ON saml_certificates (realm_id, use, status);
CREATE INDEX ix_saml_certificates_expiry ON saml_certificates (not_after) WHERE status IN ('active', 'pending', 'retiring');

CREATE TABLE instance_admins (
  user_id uuid NOT NULL REFERENCES users (id),
  granted_by_id uuid REFERENCES users (id),
  granted_at timestamptz NOT NULL DEFAULT now(),
  revoked_at timestamptz,
  mfa_required boolean NOT NULL DEFAULT true,
  is_bootstrap boolean NOT NULL DEFAULT false,
  must_rotate_credential boolean NOT NULL DEFAULT false,
  credential_rotated_at timestamptz,
  mfa_enrolled_at timestamptz,
  bootstrap_secret_ref text,
  created_at timestamptz NOT NULL DEFAULT now(),
  updated_at timestamptz NOT NULL DEFAULT now(),
  PRIMARY KEY (user_id),
  CHECK (NOT is_bootstrap OR mfa_required)
);
CREATE UNIQUE INDEX ux_instance_admins_bootstrap ON instance_admins (is_bootstrap) WHERE is_bootstrap;

CREATE TABLE instance_sessions (
  id uuid NOT NULL,
  user_id uuid NOT NULL REFERENCES users (id),
  realm_id uuid NOT NULL REFERENCES instance_auth_realms (id),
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
  CHECK (expires_at <= auth_time + interval '8 hours'),
  CHECK (absolute_expires_at <= auth_time + interval '24 hours')
);
CREATE INDEX ix_instance_sessions_user ON instance_sessions (user_id) WHERE revoked_at IS NULL;
CREATE INDEX ix_instance_sessions_expiry ON instance_sessions (expires_at);

CREATE FUNCTION identity.saml_config_check() RETURNS trigger LANGUAGE plpgsql SET search_path = pg_catalog AS $f$
DECLARE
  mt text;
  rmt text;
BEGIN
  IF NEW.workspace_id IS NULL THEN
    IF NOT EXISTS (SELECT 1 FROM public.instance_auth_realms r WHERE r.id = NEW.realm_id AND r.provider = 'saml') THEN
      RAISE EXCEPTION 'an instance saml config needs an instance realm with provider saml' USING ERRCODE = '23514';
    END IF;
    RETURN NEW;
  END IF;
  SELECT r.member_type INTO mt FROM public.auth_realms r WHERE r.workspace_id = NEW.workspace_id AND r.id = NEW.realm_id AND r.provider = 'saml';
  IF mt IS NULL THEN
    RAISE EXCEPTION 'a saml config needs a realm with provider saml' USING ERRCODE = '23514';
  END IF;
  IF NEW.jit_default_role_id IS NOT NULL THEN
    SELECT r.member_type INTO rmt FROM public.roles r WHERE r.workspace_id = NEW.workspace_id AND r.id = NEW.jit_default_role_id;
    IF rmt IS DISTINCT FROM mt THEN
      RAISE EXCEPTION 'the jit default role has the member type of the realm' USING ERRCODE = '23514';
    END IF;
  END IF;
  RETURN NEW;
END
$f$;

CREATE FUNCTION identity.instance_admin_check() RETURNS trigger LANGUAGE plpgsql SET search_path = pg_catalog AS $f$
BEGIN
  IF NOT EXISTS (SELECT 1 FROM public.users u WHERE u.id = NEW.user_id AND u.kind = 'human' AND u.status = 'active') THEN
    RAISE EXCEPTION 'an instance admin is an active human user' USING ERRCODE = '23514';
  END IF;
  RETURN NEW;
END
$f$;

CREATE FUNCTION identity.instance_admin_mirror() RETURNS trigger LANGUAGE plpgsql SET search_path = pg_catalog AS $f$
BEGIN
  IF TG_OP = 'DELETE' THEN
    UPDATE public.users SET is_instance_admin = false WHERE id = OLD.user_id;
    RETURN OLD;
  END IF;
  UPDATE public.users SET is_instance_admin = (NEW.revoked_at IS NULL) WHERE id = NEW.user_id;
  RETURN NEW;
END
$f$;

CREATE FUNCTION identity.instance_admin_keep_one() RETURNS trigger LANGUAGE plpgsql SET search_path = pg_catalog AS $f$
BEGIN
  IF OLD.revoked_at IS NULL AND NOT EXISTS (SELECT 1 FROM public.instance_admins a WHERE a.revoked_at IS NULL) THEN
    RAISE EXCEPTION 'at least one active instance admin remains' USING ERRCODE = '23514';
  END IF;
  RETURN NULL;
END
$f$;

CREATE FUNCTION identity.instance_session_check() RETURNS trigger LANGUAGE plpgsql SET search_path = pg_catalog AS $f$
BEGIN
  IF NOT EXISTS (SELECT 1 FROM public.instance_admins a WHERE a.user_id = NEW.user_id AND a.revoked_at IS NULL) THEN
    RAISE EXCEPTION 'an instance session belongs to an active instance admin' USING ERRCODE = '23514';
  END IF;
  RETURN NEW;
END
$f$;

REVOKE ALL ON FUNCTION identity.saml_config_check(), identity.instance_admin_check(), identity.instance_admin_mirror(), identity.instance_admin_keep_one(),
  identity.instance_session_check() FROM PUBLIC;
CREATE TRIGGER trg_saml_config_check AFTER INSERT OR UPDATE OF realm_id, workspace_id, jit_default_role_id ON saml_realm_config FOR EACH ROW EXECUTE FUNCTION identity.saml_config_check();
CREATE TRIGGER trg_instance_admin_check BEFORE INSERT ON instance_admins FOR EACH ROW EXECUTE FUNCTION identity.instance_admin_check();
CREATE TRIGGER trg_instance_admin_mirror AFTER INSERT OR UPDATE OF revoked_at OR DELETE ON instance_admins FOR EACH ROW EXECUTE FUNCTION identity.instance_admin_mirror();
CREATE CONSTRAINT TRIGGER trg_instance_admin_keep_one AFTER UPDATE OR DELETE ON instance_admins DEFERRABLE INITIALLY DEFERRED FOR EACH ROW EXECUTE FUNCTION identity.instance_admin_keep_one();
CREATE TRIGGER trg_instance_session_check BEFORE INSERT ON instance_sessions FOR EACH ROW EXECUTE FUNCTION identity.instance_session_check();
CREATE TRIGGER touch_updated_at BEFORE UPDATE ON instance_admins FOR EACH ROW EXECUTE FUNCTION identity.touch_updated_at();

REVOKE ALL ON instance_admins, instance_sessions FROM PUBLIC;
REVOKE ALL ON saml_realm_config, saml_certificates FROM PUBLIC;
ALTER TABLE saml_realm_config ENABLE ROW LEVEL SECURITY;
ALTER TABLE saml_realm_config FORCE ROW LEVEL SECURITY;
CREATE POLICY ws_isolation ON saml_realm_config USING (workspace_id = nullif(current_setting('app.workspace_id', true), '')::uuid) WITH CHECK (workspace_id = nullif(current_setting('app.workspace_id', true), '')::uuid);
CREATE TRIGGER touch_updated_at BEFORE UPDATE ON saml_realm_config FOR EACH ROW EXECUTE FUNCTION identity.touch_updated_at();
ALTER TABLE saml_certificates ENABLE ROW LEVEL SECURITY;
ALTER TABLE saml_certificates FORCE ROW LEVEL SECURITY;
CREATE POLICY ws_isolation ON saml_certificates USING (workspace_id = nullif(current_setting('app.workspace_id', true), '')::uuid) WITH CHECK (workspace_id = nullif(current_setting('app.workspace_id', true), '')::uuid);
CREATE TRIGGER touch_updated_at BEFORE UPDATE ON saml_certificates FOR EACH ROW EXECUTE FUNCTION identity.touch_updated_at();
GRANT SELECT (realm_id, workspace_id, id, idp_entity_id, idp_sso_url, idp_sso_binding, idp_slo_url, idp_metadata_url, idp_metadata_xml, sp_entity_id,
  acs_url, slo_url, name_id_format, sign_authn_requests, want_assertions_signed, want_assertions_encrypted, force_authn, max_auth_age_s,
  clock_skew_s, jit_provisioning, jit_default_role_id, attribute_map, group_role_map, slo_enabled, metadata_refreshed_at, created_at,
  updated_at, version) ON saml_realm_config TO draqen_app;
GRANT INSERT (realm_id, workspace_id, id, idp_entity_id, idp_sso_url, idp_sso_binding, idp_slo_url, idp_metadata_url, idp_metadata_xml, sp_entity_id,
  acs_url, slo_url, name_id_format, sign_authn_requests, want_assertions_signed, want_assertions_encrypted, force_authn, max_auth_age_s,
  clock_skew_s, jit_provisioning, jit_default_role_id, attribute_map, group_role_map, slo_enabled, metadata_refreshed_at, created_at,
  updated_at, version) ON saml_realm_config TO draqen_app;
GRANT UPDATE (realm_id, workspace_id, id, idp_entity_id, idp_sso_url, idp_sso_binding, idp_slo_url, idp_metadata_url, idp_metadata_xml, sp_entity_id,
  acs_url, slo_url, name_id_format, sign_authn_requests, want_assertions_signed, want_assertions_encrypted, force_authn, max_auth_age_s,
  clock_skew_s, jit_provisioning, jit_default_role_id, attribute_map, group_role_map, slo_enabled, metadata_refreshed_at, created_at,
  updated_at, version) ON saml_realm_config TO draqen_app;
GRANT DELETE ON saml_realm_config TO draqen_app;
GRANT SELECT (id, workspace_id, realm_id, use, status, cert_pem, fingerprint_sha256, not_before, not_after, rotated_from_id, created_by_id, created_at,
  updated_at) ON saml_certificates TO draqen_app;
GRANT INSERT (id, workspace_id, realm_id, use, status, cert_pem, fingerprint_sha256, not_before, not_after, rotated_from_id, created_by_id, created_at,
  updated_at) ON saml_certificates TO draqen_app;
GRANT UPDATE (id, workspace_id, realm_id, use, status, cert_pem, fingerprint_sha256, not_before, not_after, rotated_from_id, created_by_id, created_at,
  updated_at) ON saml_certificates TO draqen_app;
GRANT DELETE ON saml_certificates TO draqen_app;
