-- +module: identity
-- +phase: expand
-- Owner: F02 (F02-48, step 4). roles and role_permissions of data-model 01 sections 3.16 and 3.17, tenant tables with ENABLE and FORCE RLS.
-- Triggers here: member_type immutable, base role chain (acyclic, at most 3 deep), trg_rp_atom_valid (static atom or concrete pattern match, never an
-- instance or baseline atom) and trg_rp_member_type (the member type ceiling for allow rows; deny is always accepted). The existence of the field key of
-- a field.<key>.* atom needs custom_field_defs (module config) and stays with the service; trg_rp_protected, trg_rp_scope_applicable and
-- trg_scope_target_exists follow in the later identity files (protected atoms in 20261210041100, scope checks in 20261210040700).
-- Grants follow the testkit matrix (SELECT, INSERT, UPDATE on the non-secret columns, DELETE): draqen_app has no DELETE on roles, teams, workspace_members and oauth_apps
-- (soft delete, removal states and revocation; the hard purge is a definer or system path of the retention jobs, an open question), and the Owner guards are triggers of 20261210041100.
-- +goose Up

CREATE TABLE roles (
  id uuid NOT NULL,
  workspace_id uuid NOT NULL REFERENCES workspaces (id),
  system_key text CHECK (system_key IN ('owner', 'admin', 'developer', 'developer_lead', 'qa', 'product_manager', 'support_agent', 'support_lead',
    'viewer', 'customer_admin', 'customer_user', 'guest')),
  name text NOT NULL,
  name_i18n jsonb NOT NULL DEFAULT '{}'::jsonb CHECK (jsonb_typeof(name_i18n) = 'object'),
  description text,
  description_i18n jsonb NOT NULL DEFAULT '{}'::jsonb CHECK (jsonb_typeof(description_i18n) = 'object'),
  member_type text NOT NULL CHECK (member_type IN ('internal', 'customer', 'guest')),
  base_role_id uuid,
  is_protected boolean NOT NULL DEFAULT false,
  blueprint_ref text,
  published_version int NOT NULL DEFAULT 1 CHECK (published_version >= 1),
  sort_key text COLLATE "C" NOT NULL,
  deleted_at timestamptz,
  created_at timestamptz NOT NULL DEFAULT now(),
  updated_at timestamptz NOT NULL DEFAULT now(),
  version int NOT NULL DEFAULT 1 CHECK (version >= 1),
  PRIMARY KEY (id),
  UNIQUE (workspace_id, id),
  UNIQUE (workspace_id, id, member_type),
  FOREIGN KEY (workspace_id, base_role_id, member_type) REFERENCES roles (workspace_id, id, member_type),
  CHECK (system_key IS NULL OR (system_key IN ('customer_admin', 'customer_user') AND member_type = 'customer')
    OR (system_key = 'guest' AND member_type = 'guest')
    OR (system_key NOT IN ('customer_admin', 'customer_user', 'guest') AND member_type = 'internal'))
);
CREATE UNIQUE INDEX ux_roles_name ON roles (workspace_id, lower(name)) WHERE deleted_at IS NULL;
CREATE UNIQUE INDEX ux_roles_system_key ON roles (workspace_id, system_key) WHERE system_key IS NOT NULL AND deleted_at IS NULL;
CREATE INDEX ix_roles_member_type ON roles (workspace_id, member_type, sort_key) WHERE deleted_at IS NULL;
CREATE INDEX ix_roles_base_role_id ON roles (workspace_id, base_role_id) WHERE base_role_id IS NOT NULL;

CREATE TABLE role_permissions (
  id uuid NOT NULL,
  workspace_id uuid NOT NULL REFERENCES workspaces (id),
  role_id uuid NOT NULL,
  permission text NOT NULL CHECK (permission !~ '^workflow\.transition\.'),
  effect text NOT NULL CHECK (effect IN ('allow', 'deny')),
  condition jsonb,
  scope_type text NOT NULL DEFAULT 'workspace' CHECK (scope_type IN ('workspace', 'team', 'project', 'issue_type', 'customer', 'label')),
  scope_id uuid,
  orphaned_at timestamptz,
  note text,
  created_by_id uuid REFERENCES users (id),
  created_at timestamptz NOT NULL DEFAULT now(),
  updated_at timestamptz NOT NULL DEFAULT now(),
  PRIMARY KEY (id),
  UNIQUE (workspace_id, id),
  FOREIGN KEY (workspace_id, role_id) REFERENCES roles (workspace_id, id) ON DELETE CASCADE,
  CHECK ((scope_type = 'workspace' AND scope_id IS NULL) OR (scope_type IN ('team', 'project', 'issue_type', 'customer', 'label') AND scope_id IS NOT NULL))
);
CREATE UNIQUE INDEX ux_role_permissions_cell ON role_permissions (role_id, permission, effect, scope_type, coalesce(scope_id, '00000000-0000-0000-0000-000000000000'::uuid), md5(coalesce(condition::text, '')));
CREATE INDEX ix_role_permissions_permission ON role_permissions (workspace_id, permission);
CREATE INDEX ix_role_permissions_scope ON role_permissions (workspace_id, scope_type, scope_id) WHERE scope_id IS NOT NULL;

CREATE FUNCTION identity.reject_member_type_change() RETURNS trigger LANGUAGE plpgsql SET search_path = pg_catalog AS $f$
BEGIN
  IF NEW.member_type IS DISTINCT FROM OLD.member_type THEN
    RAISE EXCEPTION 'member_type is immutable on %', TG_TABLE_NAME USING ERRCODE = '23514';
  END IF;
  RETURN NEW;
END
$f$;

CREATE FUNCTION identity.role_chain_check() RETURNS trigger LANGUAGE plpgsql SET search_path = pg_catalog AS $f$
DECLARE
  cur uuid := NEW.base_role_id;
  n int := 0;
BEGIN
  WHILE cur IS NOT NULL LOOP
    n := n + 1;
    IF cur = NEW.id OR n > 3 THEN
      RAISE EXCEPTION 'the base role chain of a role has a cycle or is deeper than 3' USING ERRCODE = '23514';
    END IF;
    SELECT r.base_role_id INTO cur FROM public.roles r WHERE r.workspace_id = NEW.workspace_id AND r.id = cur;
  END LOOP;
  RETURN NEW;
END
$f$;

CREATE FUNCTION identity.atom_row(p_permission text) RETURNS public.permission_atoms LANGUAGE sql STABLE SET search_path = pg_catalog AS $f$
  SELECT a.* FROM public.permission_atoms a
  WHERE (a.kind = 'static' AND a.atom = p_permission) OR (a.kind = 'pattern' AND p_permission ~ a.pattern_regex)
  ORDER BY (a.kind = 'static') DESC, a.atom LIMIT 1
$f$;

CREATE FUNCTION identity.rp_atom_valid() RETURNS trigger LANGUAGE plpgsql SET search_path = pg_catalog AS $f$
DECLARE
  a public.permission_atoms;
BEGIN
  a := identity.atom_row(NEW.permission);
  IF a.atom IS NULL THEN
    RAISE EXCEPTION 'permission % is not a registered atom', NEW.permission USING ERRCODE = '23514';
  END IF;
  IF a.is_instance OR a.is_baseline THEN
    RAISE EXCEPTION 'permission % cannot be granted by a role', NEW.permission USING ERRCODE = '23514';
  END IF;
  RETURN NEW;
END
$f$;

CREATE FUNCTION identity.rp_member_type() RETURNS trigger LANGUAGE plpgsql SET search_path = pg_catalog AS $f$
DECLARE
  a public.permission_atoms;
  mt text;
BEGIN
  IF NEW.effect <> 'allow' THEN
    RETURN NEW;
  END IF;
  SELECT r.member_type INTO mt FROM public.roles r WHERE r.workspace_id = NEW.workspace_id AND r.id = NEW.role_id;
  a := identity.atom_row(NEW.permission);
  IF a.atom IS NOT NULL AND NOT (mt = ANY (a.allowed_member_types)) THEN
    RAISE EXCEPTION 'member_type_ceiling: % roles cannot hold %', mt, NEW.permission USING ERRCODE = '23514';
  END IF;
  RETURN NEW;
END
$f$;

REVOKE ALL ON FUNCTION identity.reject_member_type_change(), identity.role_chain_check(), identity.atom_row(text), identity.rp_atom_valid(), identity.rp_member_type() FROM PUBLIC;
GRANT EXECUTE ON FUNCTION identity.atom_row(text) TO draqen_app;
CREATE TRIGGER trg_role_member_type_immutable BEFORE UPDATE OF member_type ON roles FOR EACH ROW EXECUTE FUNCTION identity.reject_member_type_change();
CREATE TRIGGER trg_role_chain BEFORE INSERT OR UPDATE OF base_role_id ON roles FOR EACH ROW EXECUTE FUNCTION identity.role_chain_check();
CREATE TRIGGER trg_rp_atom_valid BEFORE INSERT OR UPDATE OF permission ON role_permissions FOR EACH ROW EXECUTE FUNCTION identity.rp_atom_valid();
CREATE TRIGGER trg_rp_member_type BEFORE INSERT OR UPDATE OF effect, permission, role_id ON role_permissions FOR EACH ROW EXECUTE FUNCTION identity.rp_member_type();

REVOKE ALL ON roles, role_permissions FROM PUBLIC;
ALTER TABLE roles ENABLE ROW LEVEL SECURITY;
ALTER TABLE roles FORCE ROW LEVEL SECURITY;
CREATE POLICY ws_isolation ON roles USING (workspace_id = nullif(current_setting('app.workspace_id', true), '')::uuid) WITH CHECK (workspace_id = nullif(current_setting('app.workspace_id', true), '')::uuid);
CREATE TRIGGER touch_updated_at BEFORE UPDATE ON roles FOR EACH ROW EXECUTE FUNCTION identity.touch_updated_at();
ALTER TABLE role_permissions ENABLE ROW LEVEL SECURITY;
ALTER TABLE role_permissions FORCE ROW LEVEL SECURITY;
CREATE POLICY ws_isolation ON role_permissions USING (workspace_id = nullif(current_setting('app.workspace_id', true), '')::uuid) WITH CHECK (workspace_id = nullif(current_setting('app.workspace_id', true), '')::uuid);
CREATE TRIGGER touch_updated_at BEFORE UPDATE ON role_permissions FOR EACH ROW EXECUTE FUNCTION identity.touch_updated_at();
GRANT SELECT (id, workspace_id, system_key, name, name_i18n, description, description_i18n, member_type, base_role_id, is_protected, blueprint_ref,
  published_version, sort_key, deleted_at, created_at, updated_at, version) ON roles TO draqen_app;
GRANT INSERT (id, workspace_id, system_key, name, name_i18n, description, description_i18n, member_type, base_role_id, is_protected, blueprint_ref,
  published_version, sort_key, deleted_at, created_at, updated_at, version) ON roles TO draqen_app;
GRANT UPDATE (id, workspace_id, system_key, name, name_i18n, description, description_i18n, member_type, base_role_id, is_protected, blueprint_ref,
  published_version, sort_key, deleted_at, created_at, updated_at, version) ON roles TO draqen_app;
GRANT SELECT (id, workspace_id, role_id, permission, effect, condition, scope_type, scope_id, orphaned_at, note, created_by_id, created_at, updated_at) ON role_permissions TO draqen_app;
GRANT INSERT (id, workspace_id, role_id, permission, effect, condition, scope_type, scope_id, orphaned_at, note, created_by_id, created_at, updated_at) ON role_permissions TO draqen_app;
GRANT UPDATE (id, workspace_id, role_id, permission, effect, condition, scope_type, scope_id, orphaned_at, note, created_by_id, created_at, updated_at) ON role_permissions TO draqen_app;
GRANT DELETE ON role_permissions TO draqen_app;
