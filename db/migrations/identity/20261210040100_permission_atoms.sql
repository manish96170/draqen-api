-- +module: identity
-- +phase: expand
-- Owner: F02 (F02-48, data-model 01 section 9 step 3). permission_atoms (3.15): the instance-level mirror of the permission catalogue, read-only to tenants. No
-- workspace_id and no RLS (no tenant data); draqen_app has SELECT only. No row is created here: the rows (static atoms and the three pattern rows) are loaded from the
-- generated catalogue (dq gen permissions) by the deployment, because a migration is immutable and the catalogue is not. Until the loader has run, role_permissions
-- accepts no row (its trigger finds no atom).
-- +goose Up
CREATE TABLE permission_atoms (
  atom text NOT NULL,
  kind text NOT NULL DEFAULT 'static',
  pattern_regex text,
  referent text,
  is_baseline boolean NOT NULL DEFAULT false,
  is_instance boolean NOT NULL DEFAULT false,
  allowed_member_types text[] NOT NULL,
  applicable_scopes text[] NOT NULL,
  api_scope text NOT NULL DEFAULT 'read',
  is_protected boolean NOT NULL DEFAULT false,
  entitlement_key text,
  audit_level text NOT NULL DEFAULT 'none',
  since_version text NOT NULL,
  deprecated_at timestamptz,
  PRIMARY KEY (atom),
  CHECK (kind IN ('static', 'pattern')),
  CHECK (kind <> 'static' OR atom ~ '^[a-z][a-z0-9_]*(\.[a-z0-9_]+)+$'),
  CHECK (allowed_member_types <@ ARRAY['internal', 'customer', 'guest']),
  CHECK (applicable_scopes <@ ARRAY['workspace', 'team', 'project', 'issue_type', 'customer', 'label']),
  CHECK ((kind = 'pattern') = (pattern_regex IS NOT NULL)),
  CHECK (NOT is_instance OR allowed_member_types = '{internal}'),
  CHECK (api_scope IN ('read', 'write', 'admin')),
  CHECK (audit_level IN ('none', 'log', 'security'))
);

REVOKE ALL ON permission_atoms FROM PUBLIC;
GRANT SELECT ON permission_atoms TO draqen_app;
