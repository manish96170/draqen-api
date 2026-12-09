-- +module: identity
-- +phase: expand
-- Owner: F02 (F02-48, data-model 01 section 9 step 9). groups and group_members (3.19), role_assignments (3.18) and the scope target check of the polymorphic scope
-- (scope_type, scope_id) shared with role_permissions and elevations (3.0).
-- group_members has the natural key (group_id, user_id) and no id: surrogate id with a gen_random_uuid() default, never read, for UNIQUE (workspace_id, id).
-- Not created here: groups.customer_id -> customers (module customers adds it NOT VALID, then VALIDATE).
-- identity.scope_target_exists: workspace scope needs no target, a team target must exist in the same workspace; the targets owned by later modules (project, issue type,
-- customer, label) cannot be checked yet and pass (OPEN item of the PR: their units replace the function with CREATE OR REPLACE when their tables exist).
-- Triggers: member_type of a group and subject_member_type of an assignment are immutable; an organisation group needs cross_company mode; the owner role is assigned at
-- workspace scope only (3.18).
-- Grants: draqen_app reads, creates, edits and deletes assignments and group members under RLS; groups are archived, not deleted.
-- +goose Up
CREATE FUNCTION identity.scope_target_exists(p_ws uuid, p_type text, p_id uuid) RETURNS boolean LANGUAGE sql STABLE SET search_path = pg_catalog, public AS $f$
  SELECT CASE p_type
    WHEN 'workspace' THEN p_id IS NULL
    WHEN 'team' THEN EXISTS (SELECT 1 FROM public.teams t WHERE t.workspace_id = p_ws AND t.id = p_id)
    ELSE p_id IS NOT NULL
  END
$f$;
REVOKE ALL ON FUNCTION identity.scope_target_exists(uuid, text, uuid) FROM PUBLIC;
GRANT EXECUTE ON FUNCTION identity.scope_target_exists(uuid, text, uuid) TO draqen_app;

CREATE TABLE groups (
  id uuid NOT NULL,
  workspace_id uuid NOT NULL,
  name text NOT NULL,
  description text,
  member_type text NOT NULL DEFAULT 'internal',
  source text NOT NULL DEFAULT 'manual',
  external_id text,
  customer_id uuid,
  organization_id uuid,
  archived_at timestamptz,
  created_at timestamptz NOT NULL DEFAULT now(),
  updated_at timestamptz NOT NULL DEFAULT now(),
  version int NOT NULL DEFAULT 1,
  PRIMARY KEY (id),
  UNIQUE (workspace_id, id),
  UNIQUE (workspace_id, id, member_type),
  FOREIGN KEY (workspace_id) REFERENCES workspaces (id) ON DELETE CASCADE,
  FOREIGN KEY (workspace_id, organization_id) REFERENCES workspace_organizations (workspace_id, organization_id),
  CHECK (member_type IN ('internal', 'customer', 'guest')),
  CHECK (source IN ('manual', 'scim', 'oidc', 'saml')),
  CHECK (version >= 1)
);
CREATE UNIQUE INDEX ux_groups_name ON groups (workspace_id, lower(name)) WHERE archived_at IS NULL;
CREATE UNIQUE INDEX ux_groups_external ON groups (workspace_id, source, external_id) WHERE external_id IS NOT NULL;
CREATE INDEX ix_groups_source ON groups (workspace_id, source);
CREATE INDEX ix_groups_organization_id ON groups (workspace_id, organization_id) WHERE organization_id IS NOT NULL;
CREATE INDEX ix_groups_customer_id ON groups (workspace_id, customer_id) WHERE customer_id IS NOT NULL;

CREATE TABLE group_members (
  workspace_id uuid NOT NULL,
  group_id uuid NOT NULL,
  user_id uuid NOT NULL,
  member_type text NOT NULL,
  source text NOT NULL DEFAULT 'manual',
  created_at timestamptz NOT NULL DEFAULT now(),
  id uuid NOT NULL DEFAULT gen_random_uuid(),
  PRIMARY KEY (group_id, user_id),
  UNIQUE (workspace_id, id),
  FOREIGN KEY (workspace_id) REFERENCES workspaces (id) ON DELETE CASCADE,
  FOREIGN KEY (workspace_id, group_id, member_type) REFERENCES groups (workspace_id, id, member_type) ON DELETE CASCADE,
  FOREIGN KEY (workspace_id, user_id, member_type) REFERENCES workspace_members (workspace_id, user_id, member_type) ON DELETE CASCADE
);
CREATE INDEX ix_group_members_user ON group_members (workspace_id, user_id);

CREATE TABLE role_assignments (
  id uuid NOT NULL,
  workspace_id uuid NOT NULL,
  subject_type text NOT NULL,
  user_id uuid,
  group_id uuid,
  subject_member_type text NOT NULL,
  role_id uuid NOT NULL,
  scope_type text NOT NULL DEFAULT 'workspace',
  scope_id uuid,
  access_level text,
  source text NOT NULL DEFAULT 'direct',
  source_ref_id uuid,
  expires_at timestamptz,
  reason text,
  granted_by_id uuid,
  revoked_at timestamptz,
  revoked_by_id uuid,
  created_at timestamptz NOT NULL DEFAULT now(),
  updated_at timestamptz NOT NULL DEFAULT now(),
  PRIMARY KEY (id),
  UNIQUE (workspace_id, id),
  FOREIGN KEY (workspace_id) REFERENCES workspaces (id) ON DELETE CASCADE,
  FOREIGN KEY (workspace_id, role_id, subject_member_type) REFERENCES roles (workspace_id, id, member_type),
  FOREIGN KEY (workspace_id, user_id, subject_member_type) REFERENCES workspace_members (workspace_id, user_id, member_type),
  FOREIGN KEY (workspace_id, group_id, subject_member_type) REFERENCES groups (workspace_id, id, member_type),
  CONSTRAINT fk_role_assignments_granted_by_id FOREIGN KEY (granted_by_id) REFERENCES users (id),
  CONSTRAINT fk_role_assignments_revoked_by_id FOREIGN KEY (revoked_by_id) REFERENCES users (id),
  CHECK ((subject_type = 'user' AND user_id IS NOT NULL AND group_id IS NULL) OR (subject_type = 'group' AND group_id IS NOT NULL AND user_id IS NULL)),
  CHECK (subject_member_type IN ('internal', 'customer', 'guest')),
  CHECK ((scope_type = 'workspace' AND scope_id IS NULL) OR (scope_type IN ('team', 'project', 'issue_type', 'customer', 'label') AND scope_id IS NOT NULL)),
  CHECK (source IN ('direct', 'invitation', 'elevation', 'access_request', 'group', 'scim', 'blueprint')),
  CHECK (source <> 'elevation' OR expires_at IS NOT NULL),
  CHECK (access_level IS NULL OR (subject_member_type = 'guest' AND access_level IN ('read', 'comment', 'full')))
);
CREATE UNIQUE INDEX ux_role_assignments_live ON role_assignments (workspace_id, subject_type, coalesce(user_id, group_id), role_id, scope_type, coalesce(scope_id, '00000000-0000-0000-0000-000000000000'::uuid)) WHERE revoked_at IS NULL;
CREATE INDEX ix_role_assignments_user ON role_assignments (workspace_id, user_id) WHERE revoked_at IS NULL;
CREATE INDEX ix_role_assignments_group ON role_assignments (workspace_id, group_id) WHERE revoked_at IS NULL;
CREATE INDEX ix_role_assignments_role ON role_assignments (workspace_id, role_id) WHERE revoked_at IS NULL;
CREATE INDEX ix_role_assignments_scope ON role_assignments (workspace_id, scope_type, scope_id) WHERE scope_id IS NOT NULL AND revoked_at IS NULL;
CREATE INDEX ix_role_assignments_expiry ON role_assignments (expires_at) WHERE revoked_at IS NULL AND expires_at IS NOT NULL;

ALTER TABLE groups ENABLE ROW LEVEL SECURITY;
ALTER TABLE groups FORCE ROW LEVEL SECURITY;
CREATE POLICY ws_isolation ON groups USING (workspace_id = nullif(current_setting('app.workspace_id', true), '')::uuid) WITH CHECK (workspace_id = nullif(current_setting('app.workspace_id', true), '')::uuid);
ALTER TABLE group_members ENABLE ROW LEVEL SECURITY;
ALTER TABLE group_members FORCE ROW LEVEL SECURITY;
CREATE POLICY ws_isolation ON group_members USING (workspace_id = nullif(current_setting('app.workspace_id', true), '')::uuid) WITH CHECK (workspace_id = nullif(current_setting('app.workspace_id', true), '')::uuid);
ALTER TABLE role_assignments ENABLE ROW LEVEL SECURITY;
ALTER TABLE role_assignments FORCE ROW LEVEL SECURITY;
CREATE POLICY ws_isolation ON role_assignments USING (workspace_id = nullif(current_setting('app.workspace_id', true), '')::uuid) WITH CHECK (workspace_id = nullif(current_setting('app.workspace_id', true), '')::uuid);
CREATE TRIGGER touch_updated_at BEFORE UPDATE ON groups FOR EACH ROW EXECUTE FUNCTION set_updated_at();
CREATE TRIGGER touch_updated_at BEFORE UPDATE ON role_assignments FOR EACH ROW EXECUTE FUNCTION set_updated_at();

CREATE TRIGGER trg_member_type_immutable BEFORE UPDATE ON groups FOR EACH ROW EXECUTE FUNCTION identity.trg_immutable_member_type('member_type');
CREATE TRIGGER trg_member_type_immutable BEFORE UPDATE ON role_assignments FOR EACH ROW EXECUTE FUNCTION identity.trg_immutable_member_type('subject_member_type');
CREATE TRIGGER trg_group_org_cross_company BEFORE INSERT OR UPDATE OF organization_id ON groups FOR EACH ROW EXECUTE FUNCTION identity.trg_org_requires_cross_company('organization_id');

CREATE FUNCTION identity.trg_assignment_scope() RETURNS trigger LANGUAGE plpgsql SET search_path = pg_catalog, public AS $f$
BEGIN
  IF NEW.workspace_id IS NULL THEN
    RETURN NEW;
  END IF;
  IF NEW.scope_type <> 'workspace' AND EXISTS (SELECT 1 FROM public.roles r WHERE r.workspace_id = NEW.workspace_id AND r.id = NEW.role_id AND r.system_key = 'owner') THEN
    RAISE EXCEPTION 'the owner role is assigned at workspace scope only' USING ERRCODE = '23514';
  END IF;
  IF NOT identity.scope_target_exists(NEW.workspace_id, NEW.scope_type, NEW.scope_id) THEN
    RAISE EXCEPTION 'the scope target does not exist in this workspace' USING ERRCODE = '23503';
  END IF;
  RETURN NEW;
END
$f$;
CREATE TRIGGER trg_scope_target_exists BEFORE INSERT OR UPDATE OF role_id, scope_type, scope_id ON role_assignments FOR EACH ROW EXECUTE FUNCTION identity.trg_assignment_scope();

REVOKE ALL ON groups, group_members, role_assignments FROM PUBLIC;
REVOKE ALL ON FUNCTION identity.trg_assignment_scope() FROM PUBLIC;
GRANT SELECT ON groups TO draqen_app;
GRANT INSERT ON groups TO draqen_app;
GRANT UPDATE (name, description, source, external_id, customer_id, organization_id, archived_at, version, updated_at) ON groups TO draqen_app;
GRANT SELECT ON group_members TO draqen_app;
GRANT INSERT ON group_members TO draqen_app;
GRANT UPDATE (source) ON group_members TO draqen_app;
GRANT DELETE ON group_members TO draqen_app;
GRANT SELECT ON role_assignments TO draqen_app;
GRANT INSERT ON role_assignments TO draqen_app;
GRANT UPDATE (expires_at, access_level, reason, revoked_at, revoked_by_id, updated_at) ON role_assignments TO draqen_app;
GRANT DELETE ON role_assignments TO draqen_app;
