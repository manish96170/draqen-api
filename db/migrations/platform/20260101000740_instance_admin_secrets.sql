-- +module: platform
-- +phase: expand
-- Owner: F00 (U112). managed_secrets and managed_secret_versions of data-model 06 section 5.4 (certificates and keys with rotation; the owner of the SAML
-- certificates of the identity domain). Additive: nothing existing is altered. Both are tenant tables: ENABLE and FORCE RLS with the DEC-1 ws_isolation policy and
-- UNIQUE (workspace_id, id); ids have no default (callers supply UUIDv7).
-- The pointers are bound to their own secret: (workspace_id, id, current_version_id) and (workspace_id, id, next_version_id) reference versions
-- (workspace_id, secret_id, id), so a secret cannot point at a version of another secret (review round 1). MATCH SIMPLE: a NULL next_version_id is not checked.
-- Foreign keys: versions -> secrets (composite, ON DELETE CASCADE) and secrets.current_version_id and next_version_id -> versions (composite, DEFERRABLE
-- INITIALLY DEFERRED: the secret and its first version are created in one transaction). Docs ddl 06 has no FK line for these two tables, only their two FK-support
-- indexes (created here); the FKs come from data-model 5.4 and the difference is an OPEN item of the PR. The model also lists a third FK to a table "versions"
-- (a stale duplicate of next_version_id): not created.
-- Private material (private_enc, private_dek_wrapped, private_kek_id) is never readable by any role: draqen_app has SELECT on the metadata columns only (5.4 "RLS-STD,
-- tenant select of metadata columns only, never private_*: column grants"). It may INSERT a version with the envelope and UPDATE the three columns (the
-- destruction of a retired key sets them NULL), and DELETE retired versions (job secrets.purge_retired). Secrets are never deleted by the app role.
-- The expiry sweep, the rotation and the purge jobs run as the app role after the claim (the system role does no tenant work), so no system grant is given here.
-- +goose Up

CREATE TABLE managed_secrets (
  id uuid NOT NULL,
  workspace_id uuid NOT NULL,
  owner_domain text NOT NULL,
  owner_ref text NOT NULL,
  purpose text NOT NULL CHECK (purpose IN ('saml_sp_signing', 'saml_sp_encryption', 'saml_idp_signing', 'oidc_client_secret', 'generic')),
  status text NOT NULL DEFAULT 'active' CHECK (status IN ('active', 'rotating', 'retired')),
  rotation_days int CHECK (rotation_days >= 1),
  expiry_warn_days int[] NOT NULL DEFAULT '{60,30,7}',
  current_version_id uuid NOT NULL,
  next_version_id uuid,
  version int NOT NULL DEFAULT 1 CHECK (version >= 1),
  created_at timestamptz NOT NULL DEFAULT now(),
  updated_at timestamptz NOT NULL DEFAULT now(),
  PRIMARY KEY (id),
  UNIQUE (workspace_id, id),
  UNIQUE (workspace_id, owner_domain, owner_ref, purpose)
);
CREATE INDEX ix_managed_secrets_current_version_id ON managed_secrets (workspace_id, current_version_id);
CREATE INDEX ix_managed_secrets_next_version_id ON managed_secrets (workspace_id, next_version_id) WHERE next_version_id IS NOT NULL;

CREATE TABLE managed_secret_versions (
  id uuid NOT NULL,
  workspace_id uuid NOT NULL,
  secret_id uuid NOT NULL,
  version_no int NOT NULL CHECK (version_no >= 1),
  status text NOT NULL CHECK (status IN ('active', 'next', 'retired')),
  public_cert_pem text,
  fingerprint_sha256 text,
  not_before timestamptz,
  not_after timestamptz,
  private_enc bytea,
  private_dek_wrapped bytea,
  private_kek_id text,
  created_by_type text NOT NULL DEFAULT 'user' CHECK (created_by_type IN ('user', 'api_key', 'app', 'rule', 'loop', 'integration', 'sync', 'import', 'system', 'share_link')),
  created_by_id uuid,
  activated_at timestamptz,
  retired_at timestamptz,
  created_at timestamptz NOT NULL DEFAULT now(),
  updated_at timestamptz NOT NULL DEFAULT now(),
  PRIMARY KEY (id),
  UNIQUE (workspace_id, id),
  UNIQUE (secret_id, version_no),
  UNIQUE (workspace_id, secret_id, id),
  CHECK (not_before IS NULL OR not_after IS NULL OR not_after > not_before),
  FOREIGN KEY (workspace_id, secret_id) REFERENCES managed_secrets (workspace_id, id) ON DELETE CASCADE
);
CREATE UNIQUE INDEX ux_managed_secret_versions_active ON managed_secret_versions (secret_id) WHERE status = 'active';
CREATE INDEX ix_managed_secret_versions_expiry ON managed_secret_versions (not_after) WHERE status IN ('active', 'next');

ALTER TABLE managed_secrets ADD CONSTRAINT fk_managed_secrets_current_version_id FOREIGN KEY (workspace_id, id, current_version_id) REFERENCES managed_secret_versions (workspace_id, secret_id, id) DEFERRABLE INITIALLY DEFERRED;
ALTER TABLE managed_secrets ADD CONSTRAINT fk_managed_secrets_next_version_id FOREIGN KEY (workspace_id, id, next_version_id) REFERENCES managed_secret_versions (workspace_id, secret_id, id) DEFERRABLE INITIALLY DEFERRED;

ALTER TABLE managed_secrets ENABLE ROW LEVEL SECURITY;
ALTER TABLE managed_secrets FORCE ROW LEVEL SECURITY;
CREATE POLICY ws_isolation ON managed_secrets USING (workspace_id = nullif(current_setting('app.workspace_id', true), '')::uuid) WITH CHECK (workspace_id = nullif(current_setting('app.workspace_id', true), '')::uuid);
ALTER TABLE managed_secret_versions ENABLE ROW LEVEL SECURITY;
ALTER TABLE managed_secret_versions FORCE ROW LEVEL SECURITY;
CREATE POLICY ws_isolation ON managed_secret_versions USING (workspace_id = nullif(current_setting('app.workspace_id', true), '')::uuid) WITH CHECK (workspace_id = nullif(current_setting('app.workspace_id', true), '')::uuid);

CREATE OR REPLACE FUNCTION set_updated_at() RETURNS trigger LANGUAGE plpgsql SET search_path = pg_catalog AS $f$
BEGIN
  NEW.updated_at := now();
  RETURN NEW;
END
$f$;
CREATE TRIGGER touch_updated_at BEFORE UPDATE ON managed_secrets FOR EACH ROW EXECUTE FUNCTION set_updated_at();
CREATE TRIGGER touch_updated_at BEFORE UPDATE ON managed_secret_versions FOR EACH ROW EXECUTE FUNCTION set_updated_at();

REVOKE ALL ON managed_secrets, managed_secret_versions FROM PUBLIC;
REVOKE ALL ON FUNCTION set_updated_at() FROM PUBLIC;

GRANT SELECT, INSERT ON managed_secrets TO draqen_app;
GRANT UPDATE (status, rotation_days, expiry_warn_days, current_version_id, next_version_id, version, updated_at) ON managed_secrets TO draqen_app;
GRANT SELECT (id, workspace_id, secret_id, version_no, status, public_cert_pem, fingerprint_sha256, not_before, not_after, created_by_type, created_by_id, activated_at, retired_at, created_at, updated_at) ON managed_secret_versions TO draqen_app;
GRANT INSERT, DELETE ON managed_secret_versions TO draqen_app;
GRANT UPDATE (status, private_enc, private_dek_wrapped, private_kek_id, activated_at, retired_at, updated_at) ON managed_secret_versions TO draqen_app;
