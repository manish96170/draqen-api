-- +module: identity
-- +phase: expand
-- Owner: F02 (F02-48, data-model 01 section 9 step 4). roles (3.16) and role_permissions (3.17). Roles are per workspace; the built-in roles are copied by the
-- workspace creation seed (5.1), not by this migration. role_permissions.permission is validated against permission_atoms by triggers in the authz_triggers file;
-- the scope target of an override is validated there too. The condition document is not validated here (3.17.1 is a service schema).
-- Triggers of this file: member_type of a role is immutable; the base-role chain is acyclic and at most 3 deep.
-- Grants (draqen_app only): roles are read, created and edited (soft delete by deleted_at; no DELETE: other tables point at roles and the purge of a role is a retention job),
-- role_permissions are read, created, edited and deleted under RLS; identity columns and member_type are never updated.
-- +goose Up
CREATE TABLE roles (
  id uuid NOT NULL,
  workspace_id uuid NOT NULL,
  system_key text,
  name text NOT NULL,
  name_i18n jsonb NOT NULL DEFAULT '{}',
  description text,
  description_i18n jsonb NOT NULL DEFAULT '{}',
  member_type text NOT NULL,
  base_role_id uuid,
  is_protected boolean NOT NULL DEFAULT false,
  blueprint_ref text,
  published_version int NOT NULL DEFAULT 1,
  sort_key text COLLATE "C" NOT NULL,
  deleted_at timestamptz,
  created_at timestamptz NOT NULL DEFAULT now(),
  updated_at timestamptz NOT NULL DEFAULT now(),
  version int NOT NULL DEFAULT 1,
  PRIMARY KEY (id),
  UNIQUE (workspace_id, id),
  UNIQUE (workspace_id, id, member_type),
  FOREIGN KEY (workspace_id) REFERENCES workspaces (id) ON DELETE CASCADE,
  FOREIGN KEY (workspace_id, base_role_id, member_type) REFERENCES roles (workspace_id, id, member_type),
  CHECK (member_type IN ('internal', 'customer', 'guest')),
  CHECK (system_key IS NULL OR system_key IN ('owner', 'admin', 'developer', 'developer_lead', 'qa', 'product_manager', 'support_agent', 'support_lead', 'viewer', 'customer_admin', 'customer_user', 'guest')),
  CHECK (system_key IS DISTINCT FROM 'owner' OR member_type = 'internal'),
  CHECK (system_key IS NULL OR (system_key IN ('customer_admin', 'customer_user') AND member_type = 'customer') OR (system_key = 'guest' AND member_type = 'guest')
    OR (system_key NOT IN ('customer_admin', 'customer_user', 'guest') AND member_type = 'internal')),
  CHECK (base_role_id IS DISTINCT FROM id),
  CHECK (version >= 1)
);
CREATE UNIQUE INDEX ux_roles_name ON roles (workspace_id, lower(name)) WHERE deleted_at IS NULL;
CREATE UNIQUE INDEX ux_roles_system_key ON roles (workspace_id, system_key) WHERE system_key IS NOT NULL AND deleted_at IS NULL;
CREATE INDEX ix_roles_picker ON roles (workspace_id, member_type, sort_key) WHERE deleted_at IS NULL;
CREATE INDEX ix_roles_base_role_id ON roles (workspace_id, base_role_id) WHERE base_role_id IS NOT NULL;

CREATE TABLE role_permissions (
  id uuid NOT NULL,
  workspace_id uuid NOT NULL,
  role_id uuid NOT NULL,
  permission text NOT NULL,
  effect text NOT NULL,
  condition jsonb,
  scope_type text NOT NULL DEFAULT 'workspace',
  scope_id uuid,
  orphaned_at timestamptz,
  note text,
  created_by_id uuid,
  created_at timestamptz NOT NULL DEFAULT now(),
  updated_at timestamptz NOT NULL DEFAULT now(),
  PRIMARY KEY (id),
  UNIQUE (workspace_id, id),
  FOREIGN KEY (workspace_id) REFERENCES workspaces (id) ON DELETE CASCADE,
  FOREIGN KEY (workspace_id, role_id) REFERENCES roles (workspace_id, id) ON DELETE CASCADE,
  CONSTRAINT fk_role_permissions_created_by_id FOREIGN KEY (created_by_id) REFERENCES users (id),
  CHECK (effect IN ('allow', 'deny')),
  CHECK ((scope_type = 'workspace' AND scope_id IS NULL) OR (scope_type IN ('team', 'project', 'issue_type', 'customer', 'label') AND scope_id IS NOT NULL)),
  CHECK (permission !~ '^workflow\.transition\.')
);
CREATE UNIQUE INDEX ux_role_permissions_cell ON role_permissions (role_id, permission, effect, scope_type, coalesce(scope_id, '00000000-0000-0000-0000-000000000000'::uuid), md5(coalesce(condition::text, '')));
CREATE INDEX ix_role_permissions_role_id ON role_permissions (role_id);
CREATE INDEX ix_role_permissions_permission ON role_permissions (workspace_id, permission);
CREATE INDEX ix_role_permissions_scope ON role_permissions (workspace_id, scope_type, scope_id) WHERE scope_id IS NOT NULL;

ALTER TABLE roles ENABLE ROW LEVEL SECURITY;
ALTER TABLE roles FORCE ROW LEVEL SECURITY;
CREATE POLICY ws_isolation ON roles USING (workspace_id = nullif(current_setting('app.workspace_id', true), '')::uuid) WITH CHECK (workspace_id = nullif(current_setting('app.workspace_id', true), '')::uuid);
ALTER TABLE role_permissions ENABLE ROW LEVEL SECURITY;
ALTER TABLE role_permissions FORCE ROW LEVEL SECURITY;
CREATE POLICY ws_isolation ON role_permissions USING (workspace_id = nullif(current_setting('app.workspace_id', true), '')::uuid) WITH CHECK (workspace_id = nullif(current_setting('app.workspace_id', true), '')::uuid);
CREATE TRIGGER touch_updated_at BEFORE UPDATE ON roles FOR EACH ROW EXECUTE FUNCTION set_updated_at();
CREATE TRIGGER touch_updated_at BEFORE UPDATE ON role_permissions FOR EACH ROW EXECUTE FUNCTION set_updated_at();

CREATE FUNCTION identity.trg_immutable_member_type() RETURNS trigger LANGUAGE plpgsql SET search_path = pg_catalog, public AS $f$
BEGIN
  IF to_jsonb(NEW) ->> TG_ARGV[0] IS DISTINCT FROM to_jsonb(OLD) ->> TG_ARGV[0] THEN
    RAISE EXCEPTION '% of % is immutable', TG_ARGV[0], TG_TABLE_NAME USING ERRCODE = '23514';
  END IF;
  RETURN NEW;
END
$f$;
CREATE TRIGGER trg_member_type_immutable BEFORE UPDATE ON roles FOR EACH ROW EXECUTE FUNCTION identity.trg_immutable_member_type('member_type');

CREATE FUNCTION identity.trg_role_base_chain() RETURNS trigger LANGUAGE plpgsql SET search_path = pg_catalog, public AS $f$
DECLARE
  v_cur uuid := NEW.base_role_id;
  v_next uuid;
  v_depth int := 1;
BEGIN
  WHILE v_cur IS NOT NULL LOOP
    IF v_cur = NEW.id THEN
      RAISE EXCEPTION 'the base role chain of % has a cycle', NEW.id USING ERRCODE = '23514';
    END IF;
    SELECT r.base_role_id INTO v_next FROM public.roles r WHERE r.workspace_id = NEW.workspace_id AND r.id = v_cur;
    IF v_next IS NOT NULL THEN
      v_depth := v_depth + 1;
      IF v_depth > 3 THEN
        RAISE EXCEPTION 'the base role chain of % is deeper than 3' , NEW.id USING ERRCODE = '23514';
      END IF;
    END IF;
    v_cur := v_next;
  END LOOP;
  RETURN NEW;
END
$f$;
CREATE TRIGGER trg_role_base_chain BEFORE INSERT OR UPDATE OF base_role_id ON roles FOR EACH ROW EXECUTE FUNCTION identity.trg_role_base_chain();

REVOKE ALL ON roles, role_permissions FROM PUBLIC;
REVOKE ALL ON FUNCTION identity.trg_immutable_member_type(), identity.trg_role_base_chain() FROM PUBLIC;
GRANT SELECT ON roles TO draqen_app;
GRANT INSERT ON roles TO draqen_app;
GRANT UPDATE (name, name_i18n, description, description_i18n, base_role_id, is_protected, blueprint_ref, published_version, sort_key, deleted_at, version, updated_at) ON roles TO draqen_app;
GRANT SELECT ON role_permissions TO draqen_app;
GRANT INSERT ON role_permissions TO draqen_app;
GRANT UPDATE (effect, condition, orphaned_at, note, updated_at) ON role_permissions TO draqen_app;
GRANT DELETE ON role_permissions TO draqen_app;
