-- +module: identity
-- +phase: expand
-- Owner: F02 (F02-48, step 9). groups, group_members and role_assignments (data-model 01 sections 3.18 and 3.19) and the scope target triggers.
-- identity.scope_target_exists(ws, scope_type, scope_id) is the single place that knows which tables hold scope targets: workspace and team are checked here;
-- project, issue_type, customer and label return false (fail closed) until the module that owns the table replaces the function with its own check, which
-- is how the 'scope target validation for project, issue_type, label and customer' of step 14 lands after the 02, 04 and 05 base units (CREATE OR REPLACE in
-- their migration). trg_scope_target_exists is attached to role_permissions and role_assignments here and to elevations in 20261210041000.
-- group_members has a composite primary key and no id in the model; it gets an id with a default (migrationlint, open convention question). customer_id has no
-- foreign key yet (customers is F14-44). trg_group_org_cross_company and the same-organisation member rule follow data-model 3.19.
-- +goose Up

CREATE TABLE groups (
  id uuid NOT NULL,
  workspace_id uuid NOT NULL REFERENCES workspaces (id),
  name text NOT NULL,
  description text,
  member_type text NOT NULL DEFAULT 'internal' CHECK (member_type IN ('internal', 'customer', 'guest')),
  source text NOT NULL DEFAULT 'manual' CHECK (source IN ('manual', 'scim', 'oidc', 'saml')),
  external_id text,
  customer_id uuid,
  organization_id uuid,
  archived_at timestamptz,
  created_at timestamptz NOT NULL DEFAULT now(),
  updated_at timestamptz NOT NULL DEFAULT now(),
  version int NOT NULL DEFAULT 1 CHECK (version >= 1),
  PRIMARY KEY (id),
  UNIQUE (workspace_id, id),
  UNIQUE (workspace_id, id, member_type),
  FOREIGN KEY (workspace_id, organization_id) REFERENCES workspace_organizations (workspace_id, organization_id)
);
CREATE UNIQUE INDEX ux_groups_name ON groups (workspace_id, lower(name)) WHERE archived_at IS NULL;
CREATE UNIQUE INDEX ux_groups_external ON groups (workspace_id, source, external_id) WHERE external_id IS NOT NULL;
CREATE INDEX ix_groups_source ON groups (workspace_id, source);
CREATE INDEX ix_groups_organization_id ON groups (workspace_id, organization_id) WHERE organization_id IS NOT NULL;
CREATE INDEX ix_groups_customer_id ON groups (workspace_id, customer_id) WHERE customer_id IS NOT NULL;

CREATE TABLE group_members (
  workspace_id uuid NOT NULL REFERENCES workspaces (id),
  group_id uuid NOT NULL,
  user_id uuid NOT NULL,
  id uuid NOT NULL DEFAULT gen_random_uuid(),
  member_type text NOT NULL CHECK (member_type IN ('internal', 'customer', 'guest')),
  source text NOT NULL DEFAULT 'manual',
  created_at timestamptz NOT NULL DEFAULT now(),
  PRIMARY KEY (group_id, user_id),
  UNIQUE (workspace_id, id),
  FOREIGN KEY (workspace_id, group_id, member_type) REFERENCES groups (workspace_id, id, member_type) ON DELETE CASCADE,
  FOREIGN KEY (workspace_id, user_id, member_type) REFERENCES workspace_members (workspace_id, user_id, member_type) ON DELETE CASCADE
);
CREATE INDEX ix_group_members_user ON group_members (workspace_id, user_id);

CREATE TABLE role_assignments (
  id uuid NOT NULL,
  workspace_id uuid NOT NULL REFERENCES workspaces (id),
  subject_type text NOT NULL CHECK (subject_type IN ('user', 'group')),
  user_id uuid,
  group_id uuid,
  subject_member_type text NOT NULL CHECK (subject_member_type IN ('internal', 'customer', 'guest')),
  role_id uuid NOT NULL,
  scope_type text NOT NULL DEFAULT 'workspace' CHECK (scope_type IN ('workspace', 'team', 'project', 'issue_type', 'customer', 'label')),
  scope_id uuid,
  access_level text,
  source text NOT NULL DEFAULT 'direct' CHECK (source IN ('direct', 'invitation', 'elevation', 'access_request', 'group', 'scim', 'blueprint')),
  source_ref_id uuid,
  expires_at timestamptz,
  reason text,
  granted_by_id uuid REFERENCES users (id),
  revoked_at timestamptz,
  revoked_by_id uuid REFERENCES users (id),
  created_at timestamptz NOT NULL DEFAULT now(),
  updated_at timestamptz NOT NULL DEFAULT now(),
  PRIMARY KEY (id),
  UNIQUE (workspace_id, id),
  FOREIGN KEY (workspace_id, role_id, subject_member_type) REFERENCES roles (workspace_id, id, member_type),
  FOREIGN KEY (workspace_id, user_id, subject_member_type) REFERENCES workspace_members (workspace_id, user_id, member_type),
  FOREIGN KEY (workspace_id, group_id, subject_member_type) REFERENCES groups (workspace_id, id, member_type),
  CHECK ((subject_type = 'user' AND user_id IS NOT NULL AND group_id IS NULL) OR (subject_type = 'group' AND group_id IS NOT NULL AND user_id IS NULL)),
  CHECK ((scope_type = 'workspace' AND scope_id IS NULL) OR (scope_type IN ('team', 'project', 'issue_type', 'customer', 'label') AND scope_id IS NOT NULL)),
  CHECK (source <> 'elevation' OR expires_at IS NOT NULL),
  CHECK (access_level IS NULL OR (subject_member_type = 'guest' AND access_level IN ('read', 'comment', 'full')))
);
CREATE UNIQUE INDEX ux_role_assignments_live ON role_assignments (workspace_id, subject_type, coalesce(user_id, group_id), role_id, scope_type, coalesce(scope_id, '00000000-0000-0000-0000-000000000000'::uuid)) WHERE revoked_at IS NULL;
CREATE INDEX ix_role_assignments_user ON role_assignments (workspace_id, user_id) WHERE revoked_at IS NULL;
CREATE INDEX ix_role_assignments_group ON role_assignments (workspace_id, group_id) WHERE revoked_at IS NULL;
CREATE INDEX ix_role_assignments_role ON role_assignments (workspace_id, role_id) WHERE revoked_at IS NULL;
CREATE INDEX ix_role_assignments_scope ON role_assignments (workspace_id, scope_type, scope_id) WHERE scope_id IS NOT NULL AND revoked_at IS NULL;
CREATE INDEX ix_role_assignments_expiry ON role_assignments (expires_at) WHERE revoked_at IS NULL AND expires_at IS NOT NULL;

CREATE FUNCTION identity.scope_target_exists(p_ws uuid, p_type text, p_id uuid) RETURNS boolean LANGUAGE sql STABLE SET search_path = pg_catalog AS $f$
  SELECT CASE p_type
    WHEN 'workspace' THEN p_id IS NULL
    WHEN 'team' THEN EXISTS (SELECT 1 FROM public.teams t WHERE t.workspace_id = p_ws AND t.id = p_id)
    ELSE false
  END
$f$;

CREATE FUNCTION identity.scope_target_check() RETURNS trigger LANGUAGE plpgsql SET search_path = pg_catalog AS $f$
BEGIN
  IF NOT identity.scope_target_exists(NEW.workspace_id, NEW.scope_type, NEW.scope_id) THEN
    RAISE EXCEPTION 'scope target % % does not exist in the workspace', NEW.scope_type, NEW.scope_id USING ERRCODE = '23503';
  END IF;
  RETURN NEW;
END
$f$;

CREATE FUNCTION identity.rp_scope_applicable() RETURNS trigger LANGUAGE plpgsql SET search_path = pg_catalog AS $f$
DECLARE
  a public.permission_atoms;
BEGIN
  a := identity.atom_row(NEW.permission);
  IF a.atom IS NOT NULL AND NEW.scope_type <> 'workspace' AND NOT (NEW.scope_type = ANY (a.applicable_scopes)) THEN
    RAISE EXCEPTION 'scope % is not applicable to %', NEW.scope_type, NEW.permission USING ERRCODE = '23514';
  END IF;
  RETURN NEW;
END
$f$;

CREATE FUNCTION identity.assignment_check() RETURNS trigger LANGUAGE plpgsql SET search_path = pg_catalog AS $f$
BEGIN
  IF NEW.subject_member_type IS DISTINCT FROM OLD.subject_member_type THEN
    RAISE EXCEPTION 'subject_member_type is immutable' USING ERRCODE = '23514';
  END IF;
  RETURN NEW;
END
$f$;

CREATE FUNCTION identity.assignment_owner_scope() RETURNS trigger LANGUAGE plpgsql SET search_path = pg_catalog AS $f$
BEGIN
  IF NEW.scope_type <> 'workspace' AND EXISTS (SELECT 1 FROM public.roles r WHERE r.workspace_id = NEW.workspace_id AND r.id = NEW.role_id AND r.system_key = 'owner') THEN
    RAISE EXCEPTION 'the owner role is assigned at workspace scope only' USING ERRCODE = '23514';
  END IF;
  RETURN NEW;
END
$f$;

CREATE FUNCTION identity.group_members_same_org() RETURNS trigger LANGUAGE plpgsql SET search_path = pg_catalog AS $f$
BEGIN
  IF EXISTS (SELECT 1 FROM public.groups g WHERE g.workspace_id = NEW.workspace_id AND g.id = NEW.group_id AND g.organization_id IS NOT NULL
      AND g.organization_id IS DISTINCT FROM (SELECT m.organization_id FROM public.workspace_members m WHERE m.workspace_id = NEW.workspace_id AND m.user_id = NEW.user_id)) THEN
    RAISE EXCEPTION 'members of an organisation group share its organization' USING ERRCODE = '23514';
  END IF;
  RETURN NEW;
END
$f$;

REVOKE ALL ON FUNCTION identity.scope_target_exists(uuid, text, uuid), identity.scope_target_check(), identity.rp_scope_applicable(), identity.assignment_check(),
  identity.assignment_owner_scope(), identity.group_members_same_org() FROM PUBLIC;
GRANT EXECUTE ON FUNCTION identity.scope_target_exists(uuid, text, uuid) TO draqen_app;
CREATE TRIGGER trg_group_member_type_immutable BEFORE UPDATE OF member_type ON groups FOR EACH ROW EXECUTE FUNCTION identity.reject_member_type_change();
CREATE TRIGGER trg_group_org_cross_company AFTER INSERT OR UPDATE OF organization_id ON groups FOR EACH ROW EXECUTE FUNCTION identity.org_requires_cross_company();
CREATE TRIGGER trg_group_members_same_org AFTER INSERT ON group_members FOR EACH ROW EXECUTE FUNCTION identity.group_members_same_org();
CREATE TRIGGER trg_assignment_immutable BEFORE UPDATE OF subject_member_type ON role_assignments FOR EACH ROW EXECUTE FUNCTION identity.assignment_check();
CREATE TRIGGER trg_assignment_owner_scope BEFORE INSERT OR UPDATE OF role_id, scope_type ON role_assignments FOR EACH ROW EXECUTE FUNCTION identity.assignment_owner_scope();
CREATE TRIGGER trg_scope_target_exists AFTER INSERT OR UPDATE OF scope_type, scope_id ON role_assignments FOR EACH ROW EXECUTE FUNCTION identity.scope_target_check();
CREATE TRIGGER trg_rp_scope_target_exists AFTER INSERT OR UPDATE OF scope_type, scope_id ON role_permissions FOR EACH ROW EXECUTE FUNCTION identity.scope_target_check();
CREATE TRIGGER trg_rp_scope_applicable BEFORE INSERT OR UPDATE OF permission, scope_type ON role_permissions FOR EACH ROW EXECUTE FUNCTION identity.rp_scope_applicable();

REVOKE ALL ON groups, group_members, role_assignments FROM PUBLIC;
ALTER TABLE groups ENABLE ROW LEVEL SECURITY;
ALTER TABLE groups FORCE ROW LEVEL SECURITY;
CREATE POLICY ws_isolation ON groups USING (workspace_id = nullif(current_setting('app.workspace_id', true), '')::uuid) WITH CHECK (workspace_id = nullif(current_setting('app.workspace_id', true), '')::uuid);
CREATE TRIGGER touch_updated_at BEFORE UPDATE ON groups FOR EACH ROW EXECUTE FUNCTION identity.touch_updated_at();
ALTER TABLE group_members ENABLE ROW LEVEL SECURITY;
ALTER TABLE group_members FORCE ROW LEVEL SECURITY;
CREATE POLICY ws_isolation ON group_members USING (workspace_id = nullif(current_setting('app.workspace_id', true), '')::uuid) WITH CHECK (workspace_id = nullif(current_setting('app.workspace_id', true), '')::uuid);
ALTER TABLE role_assignments ENABLE ROW LEVEL SECURITY;
ALTER TABLE role_assignments FORCE ROW LEVEL SECURITY;
CREATE POLICY ws_isolation ON role_assignments USING (workspace_id = nullif(current_setting('app.workspace_id', true), '')::uuid) WITH CHECK (workspace_id = nullif(current_setting('app.workspace_id', true), '')::uuid);
CREATE TRIGGER touch_updated_at BEFORE UPDATE ON role_assignments FOR EACH ROW EXECUTE FUNCTION identity.touch_updated_at();
GRANT SELECT (id, workspace_id, name, description, member_type, source, external_id, customer_id, organization_id, archived_at, created_at, updated_at,
  version) ON groups TO draqen_app;
GRANT INSERT (id, workspace_id, name, description, member_type, source, external_id, customer_id, organization_id, archived_at, created_at, updated_at,
  version) ON groups TO draqen_app;
GRANT UPDATE (id, workspace_id, name, description, member_type, source, external_id, customer_id, organization_id, archived_at, created_at, updated_at,
  version) ON groups TO draqen_app;
GRANT DELETE ON groups TO draqen_app;
GRANT SELECT (workspace_id, group_id, user_id, id, member_type, source, created_at) ON group_members TO draqen_app;
GRANT INSERT (workspace_id, group_id, user_id, id, member_type, source, created_at) ON group_members TO draqen_app;
GRANT UPDATE (workspace_id, group_id, user_id, id, member_type, source, created_at) ON group_members TO draqen_app;
GRANT DELETE ON group_members TO draqen_app;
GRANT SELECT (id, workspace_id, subject_type, user_id, group_id, subject_member_type, role_id, scope_type, scope_id, access_level, source, source_ref_id,
  expires_at, reason, granted_by_id, revoked_at, revoked_by_id, created_at, updated_at) ON role_assignments TO draqen_app;
GRANT INSERT (id, workspace_id, subject_type, user_id, group_id, subject_member_type, role_id, scope_type, scope_id, access_level, source, source_ref_id,
  expires_at, reason, granted_by_id, revoked_at, revoked_by_id, created_at, updated_at) ON role_assignments TO draqen_app;
GRANT UPDATE (id, workspace_id, subject_type, user_id, group_id, subject_member_type, role_id, scope_type, scope_id, access_level, source, source_ref_id,
  expires_at, reason, granted_by_id, revoked_at, revoked_by_id, created_at, updated_at) ON role_assignments TO draqen_app;
GRANT DELETE ON role_assignments TO draqen_app;
