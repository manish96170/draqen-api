-- +module: identity
-- +phase: expand
-- Owner: F02 (F02-48, step 5). workspace_members, organizations and workspace_organizations of data-model 01 sections 3.9 and 3.11, plus organization_grants of
-- section P1 (a tenant table of domain 01 whose parents are the two organisation tables; its scope triggers trg_org_grant_scope and trg_org_grant_cap
-- are tier later and not built here). counts_as_seat is the v0.5 form status = 'active' (a generated column, so no expand-contract swap is needed).
-- Surrogate id: workspace_organizations has a composite primary key and no id in the model; migrationlint requires UNIQUE (workspace_id, id) on every tenant
-- table, so it gets an id with a default (the same open convention question as U81, U105 and U112). customer_id has no foreign key yet: customers is a
-- module of F14-44, which adds the key in its own module (design note option b). Organisation columns fail by trigger while the workspace is single_company.
-- organizations and workspace_organizations are read-only for draqen_app (organizations policy in 20261210041500); creation and linking are definer functions (identity.create_organization, F02).
-- +goose Up

CREATE TABLE organizations (
  id uuid NOT NULL,
  slug text NOT NULL CHECK (slug = lower(slug)),
  name text NOT NULL,
  status text NOT NULL DEFAULT 'active' CHECK (status IN ('active', 'archived')),
  created_at timestamptz NOT NULL DEFAULT now(),
  updated_at timestamptz NOT NULL DEFAULT now(),
  PRIMARY KEY (id),
  UNIQUE (slug)
);

CREATE TABLE workspace_organizations (
  workspace_id uuid NOT NULL REFERENCES workspaces (id),
  organization_id uuid NOT NULL REFERENCES organizations (id),
  id uuid NOT NULL DEFAULT gen_random_uuid(),
  status text NOT NULL DEFAULT 'active' CHECK (status IN ('active', 'removed')),
  joined_at timestamptz NOT NULL DEFAULT now(),
  PRIMARY KEY (workspace_id, organization_id),
  UNIQUE (workspace_id, id)
);
CREATE INDEX ix_workspace_organizations_org ON workspace_organizations (organization_id);

CREATE TABLE workspace_members (
  id uuid NOT NULL,
  workspace_id uuid NOT NULL REFERENCES workspaces (id),
  user_id uuid NOT NULL REFERENCES users (id),
  member_type text NOT NULL CHECK (member_type IN ('internal', 'customer', 'guest')),
  role_id uuid NOT NULL,
  status text NOT NULL DEFAULT 'active' CHECK (status IN ('active', 'pending', 'suspended', 'placeholder', 'removed')),
  customer_id uuid,
  organization_id uuid,
  title text,
  expires_at timestamptz,
  invited_by_id uuid REFERENCES users (id),
  joined_at timestamptz,
  last_active_at timestamptz,
  suspended_at timestamptz,
  suspended_by_id uuid REFERENCES users (id),
  removed_at timestamptz,
  removed_by_id uuid REFERENCES users (id),
  counts_as_seat boolean GENERATED ALWAYS AS (status = 'active') STORED,
  created_at timestamptz NOT NULL DEFAULT now(),
  updated_at timestamptz NOT NULL DEFAULT now(),
  version int NOT NULL DEFAULT 1 CHECK (version >= 1),
  PRIMARY KEY (id),
  UNIQUE (workspace_id, user_id),
  UNIQUE (workspace_id, id),
  UNIQUE (workspace_id, user_id, member_type),
  FOREIGN KEY (workspace_id, role_id, member_type) REFERENCES roles (workspace_id, id, member_type),
  FOREIGN KEY (workspace_id, organization_id) REFERENCES workspace_organizations (workspace_id, organization_id),
  CHECK (member_type = 'customer' OR customer_id IS NULL),
  CHECK (member_type <> 'guest' OR expires_at IS NOT NULL),
  CHECK (status <> 'placeholder' OR joined_at IS NULL),
  CHECK (organization_id IS NULL OR member_type <> 'guest')
);
CREATE INDEX ix_workspace_members_user ON workspace_members (user_id, status);
CREATE INDEX ix_workspace_members_role_id ON workspace_members (workspace_id, role_id);
CREATE INDEX ix_workspace_members_customer_id ON workspace_members (workspace_id, customer_id) WHERE customer_id IS NOT NULL;
CREATE INDEX ix_workspace_members_organization_id ON workspace_members (workspace_id, organization_id) WHERE organization_id IS NOT NULL;
CREATE INDEX ix_workspace_members_seats ON workspace_members (workspace_id, member_type) WHERE counts_as_seat;
CREATE INDEX ix_workspace_members_expiry ON workspace_members (workspace_id, member_type, expires_at) WHERE expires_at IS NOT NULL AND status = 'active';

CREATE TABLE organization_grants (
  id uuid NOT NULL,
  workspace_id uuid NOT NULL REFERENCES workspaces (id),
  grantor_org_id uuid NOT NULL,
  grantee_org_id uuid NOT NULL,
  scope_type text NOT NULL CHECK (scope_type IN ('issue', 'team', 'project')),
  scope_id uuid NOT NULL,
  level text NOT NULL DEFAULT 'view' CHECK (level IN ('view', 'comment')),
  expires_at timestamptz NOT NULL DEFAULT now() + interval '90 days',
  granted_by_id uuid NOT NULL REFERENCES users (id),
  note text CHECK (char_length(note) <= 500),
  revoked_at timestamptz,
  revoked_by_id uuid REFERENCES users (id),
  version int NOT NULL DEFAULT 1 CHECK (version >= 1),
  created_at timestamptz NOT NULL DEFAULT now(),
  updated_at timestamptz NOT NULL DEFAULT now(),
  PRIMARY KEY (id),
  UNIQUE (workspace_id, id),
  FOREIGN KEY (workspace_id, grantor_org_id) REFERENCES workspace_organizations (workspace_id, organization_id),
  FOREIGN KEY (workspace_id, grantee_org_id) REFERENCES workspace_organizations (workspace_id, organization_id),
  CHECK (grantee_org_id <> grantor_org_id),
  CHECK (expires_at <= created_at + interval '365 days')
);
CREATE UNIQUE INDEX ux_organization_grants_live ON organization_grants (workspace_id, grantor_org_id, grantee_org_id, scope_type, scope_id) WHERE revoked_at IS NULL;
CREATE INDEX ix_organization_grants_grantee ON organization_grants (workspace_id, grantee_org_id) WHERE revoked_at IS NULL;
CREATE INDEX ix_organization_grants_grantor ON organization_grants (workspace_id, grantor_org_id) WHERE revoked_at IS NULL;
CREATE INDEX ix_organization_grants_scope ON organization_grants (workspace_id, scope_type, scope_id) WHERE revoked_at IS NULL;
CREATE INDEX ix_organization_grants_expiry ON organization_grants (expires_at) WHERE revoked_at IS NULL;

CREATE FUNCTION identity.org_requires_cross_company() RETURNS trigger LANGUAGE plpgsql SET search_path = pg_catalog AS $f$
BEGIN
  IF NEW.organization_id IS NOT NULL AND NOT EXISTS (SELECT 1 FROM public.workspaces w WHERE w.id = NEW.workspace_id AND w.mode = 'cross_company') THEN
    RAISE EXCEPTION 'organization_id needs a workspace in cross_company mode' USING ERRCODE = '23514';
  END IF;
  RETURN NEW;
END
$f$;

CREATE FUNCTION identity.ws_requires_cross_company() RETURNS trigger LANGUAGE plpgsql SET search_path = pg_catalog AS $f$
BEGIN
  IF NOT EXISTS (SELECT 1 FROM public.workspaces w WHERE w.id = NEW.workspace_id AND w.mode = 'cross_company') THEN
    RAISE EXCEPTION '% rows need a workspace in cross_company mode', TG_TABLE_NAME USING ERRCODE = '23514';
  END IF;
  RETURN NEW;
END
$f$;

REVOKE ALL ON FUNCTION identity.org_requires_cross_company(), identity.ws_requires_cross_company() FROM PUBLIC;
CREATE TRIGGER trg_member_type_immutable BEFORE UPDATE OF member_type ON workspace_members FOR EACH ROW EXECUTE FUNCTION identity.reject_member_type_change();
CREATE TRIGGER trg_member_org_cross_company AFTER INSERT OR UPDATE OF organization_id ON workspace_members FOR EACH ROW EXECUTE FUNCTION identity.org_requires_cross_company();
CREATE TRIGGER trg_wo_cross_company AFTER INSERT ON workspace_organizations FOR EACH ROW EXECUTE FUNCTION identity.ws_requires_cross_company();
CREATE TRIGGER trg_org_grant_mode AFTER INSERT ON organization_grants FOR EACH ROW EXECUTE FUNCTION identity.ws_requires_cross_company();
CREATE TRIGGER touch_updated_at BEFORE UPDATE ON organizations FOR EACH ROW EXECUTE FUNCTION identity.touch_updated_at();

REVOKE ALL ON organizations FROM PUBLIC;
ALTER TABLE organizations ENABLE ROW LEVEL SECURITY;
ALTER TABLE organizations FORCE ROW LEVEL SECURITY;
GRANT SELECT ON organizations TO draqen_app;
REVOKE ALL ON workspace_organizations FROM PUBLIC;
ALTER TABLE workspace_organizations ENABLE ROW LEVEL SECURITY;
ALTER TABLE workspace_organizations FORCE ROW LEVEL SECURITY;
CREATE POLICY ws_isolation ON workspace_organizations USING (workspace_id = nullif(current_setting('app.workspace_id', true), '')::uuid) WITH CHECK (workspace_id = nullif(current_setting('app.workspace_id', true), '')::uuid);
GRANT SELECT (workspace_id, organization_id, id, status, joined_at) ON workspace_organizations TO draqen_app;
REVOKE ALL ON workspace_members, organization_grants FROM PUBLIC;
ALTER TABLE workspace_members ENABLE ROW LEVEL SECURITY;
ALTER TABLE workspace_members FORCE ROW LEVEL SECURITY;
CREATE POLICY ws_isolation ON workspace_members USING (workspace_id = nullif(current_setting('app.workspace_id', true), '')::uuid) WITH CHECK (workspace_id = nullif(current_setting('app.workspace_id', true), '')::uuid);
CREATE TRIGGER touch_updated_at BEFORE UPDATE ON workspace_members FOR EACH ROW EXECUTE FUNCTION identity.touch_updated_at();
ALTER TABLE organization_grants ENABLE ROW LEVEL SECURITY;
ALTER TABLE organization_grants FORCE ROW LEVEL SECURITY;
CREATE POLICY ws_isolation ON organization_grants USING (workspace_id = nullif(current_setting('app.workspace_id', true), '')::uuid) WITH CHECK (workspace_id = nullif(current_setting('app.workspace_id', true), '')::uuid);
CREATE TRIGGER touch_updated_at BEFORE UPDATE ON organization_grants FOR EACH ROW EXECUTE FUNCTION identity.touch_updated_at();
GRANT SELECT (id, workspace_id, user_id, member_type, role_id, status, customer_id, organization_id, title, expires_at, invited_by_id, joined_at,
  last_active_at, suspended_at, suspended_by_id, removed_at, removed_by_id, counts_as_seat, created_at, updated_at, version) ON workspace_members TO draqen_app;
GRANT INSERT (id, workspace_id, user_id, member_type, role_id, status, customer_id, organization_id, title, expires_at, invited_by_id, joined_at,
  last_active_at, suspended_at, suspended_by_id, removed_at, removed_by_id, counts_as_seat, created_at, updated_at, version) ON workspace_members TO draqen_app;
GRANT UPDATE (id, workspace_id, user_id, member_type, role_id, status, customer_id, organization_id, title, expires_at, invited_by_id, joined_at,
  last_active_at, suspended_at, suspended_by_id, removed_at, removed_by_id, counts_as_seat, created_at, updated_at, version) ON workspace_members TO draqen_app;
GRANT SELECT (id, workspace_id, grantor_org_id, grantee_org_id, scope_type, scope_id, level, expires_at, granted_by_id, note, revoked_at, revoked_by_id,
  version, created_at, updated_at) ON organization_grants TO draqen_app;
GRANT INSERT (id, workspace_id, grantor_org_id, grantee_org_id, scope_type, scope_id, level, expires_at, granted_by_id, note, revoked_at, revoked_by_id,
  version, created_at, updated_at) ON organization_grants TO draqen_app;
GRANT UPDATE (id, workspace_id, grantor_org_id, grantee_org_id, scope_type, scope_id, level, expires_at, granted_by_id, note, revoked_at, revoked_by_id,
  version, created_at, updated_at) ON organization_grants TO draqen_app;
GRANT DELETE ON organization_grants TO draqen_app;
