-- +module: identity
-- +phase: expand
-- Owner: F02 (F02-48, data-model 01 section 9 step 5). workspace_members (3.9), organizations and workspace_organizations (3.11, cross-company mode).
-- workspace_organizations has a natural key (workspace_id, organization_id) and no id: it gets a surrogate id with a gen_random_uuid() default, never read, only for
-- the UNIQUE (workspace_id, id) that migrationlint requires on every tenant table (the convention of the platform migrations).
-- counts_as_seat is the stored generated column status = 'active' of the v0.5 seat policy (4.1.1); the matching index is in the late index file.
-- Not created here: workspace_members.customer_id -> customers (module customers runs later and adds the constraint NOT VALID, then VALIDATE); the seat event trigger
-- and identity.seat_units (OPEN: they need the outbox event contract and are not part of this unit's acceptance).
-- A validating trigger lets a row without workspace_id through: NOT NULL and the RLS check refuse it (the isolation suite expects the policy to answer).
-- Triggers: member_type is immutable; rows with an organisation need workspaces.mode = 'cross_company' (3.11).
-- Grants: workspace_members is read, created and edited by draqen_app under RLS (no DELETE: a removed member stays while any table points at it, 3.9; the 2 year purge is a retention job) (identity columns and member_type never updated, counts_as_seat is generated).
-- organizations is instance-level: draqen_app reads the organisations linked to its workspace (policy in the rls_force file) and writes nothing; workspace_organizations
-- is read-only (the links are created by the definer function identity.create_organization, not created here).
-- +goose Up
CREATE TABLE organizations (
  id uuid NOT NULL,
  slug citext NOT NULL,
  name text NOT NULL,
  status text NOT NULL DEFAULT 'active',
  created_at timestamptz NOT NULL DEFAULT now(),
  updated_at timestamptz NOT NULL DEFAULT now(),
  PRIMARY KEY (id),
  UNIQUE (slug),
  CHECK (status IN ('active', 'archived'))
);

CREATE TABLE workspace_organizations (
  workspace_id uuid NOT NULL,
  organization_id uuid NOT NULL,
  status text NOT NULL DEFAULT 'active',
  joined_at timestamptz NOT NULL DEFAULT now(),
  id uuid NOT NULL DEFAULT gen_random_uuid(),
  PRIMARY KEY (workspace_id, organization_id),
  UNIQUE (workspace_id, id),
  FOREIGN KEY (workspace_id) REFERENCES workspaces (id) ON DELETE CASCADE,
  FOREIGN KEY (organization_id) REFERENCES organizations (id),
  CHECK (status IN ('active', 'removed'))
);
CREATE INDEX ix_workspace_organizations_organization_id ON workspace_organizations (organization_id);

CREATE TABLE workspace_members (
  id uuid NOT NULL,
  workspace_id uuid NOT NULL,
  user_id uuid NOT NULL,
  member_type text NOT NULL,
  role_id uuid NOT NULL,
  status text NOT NULL DEFAULT 'active',
  customer_id uuid,
  organization_id uuid,
  title text,
  expires_at timestamptz,
  invited_by_id uuid,
  joined_at timestamptz,
  last_active_at timestamptz,
  suspended_at timestamptz,
  suspended_by_id uuid,
  removed_at timestamptz,
  removed_by_id uuid,
  counts_as_seat boolean GENERATED ALWAYS AS (status = 'active') STORED NOT NULL,
  created_at timestamptz NOT NULL DEFAULT now(),
  updated_at timestamptz NOT NULL DEFAULT now(),
  version int NOT NULL DEFAULT 1,
  PRIMARY KEY (id),
  UNIQUE (workspace_id, user_id),
  UNIQUE (workspace_id, id),
  UNIQUE (workspace_id, user_id, member_type),
  FOREIGN KEY (workspace_id) REFERENCES workspaces (id) ON DELETE CASCADE,
  FOREIGN KEY (user_id) REFERENCES users (id),
  FOREIGN KEY (workspace_id, role_id, member_type) REFERENCES roles (workspace_id, id, member_type),
  FOREIGN KEY (workspace_id, organization_id) REFERENCES workspace_organizations (workspace_id, organization_id),
  CONSTRAINT fk_workspace_members_invited_by_id FOREIGN KEY (invited_by_id) REFERENCES users (id),
  CONSTRAINT fk_workspace_members_suspended_by_id FOREIGN KEY (suspended_by_id) REFERENCES users (id),
  CONSTRAINT fk_workspace_members_removed_by_id FOREIGN KEY (removed_by_id) REFERENCES users (id),
  CHECK (member_type IN ('internal', 'customer', 'guest')),
  CHECK (status IN ('active', 'pending', 'suspended', 'placeholder', 'removed')),
  CHECK (member_type = 'customer' OR customer_id IS NULL),
  CHECK (member_type <> 'guest' OR expires_at IS NOT NULL),
  CHECK (status <> 'placeholder' OR joined_at IS NULL),
  CHECK (organization_id IS NULL OR member_type <> 'guest'),
  CHECK (version >= 1)
);
CREATE INDEX ix_workspace_members_role_id ON workspace_members (workspace_id, role_id);
CREATE INDEX ix_workspace_members_customer_id ON workspace_members (workspace_id, customer_id) WHERE customer_id IS NOT NULL;
CREATE INDEX ix_workspace_members_organization_id ON workspace_members (workspace_id, organization_id) WHERE organization_id IS NOT NULL;

ALTER TABLE organizations ENABLE ROW LEVEL SECURITY;
ALTER TABLE organizations FORCE ROW LEVEL SECURITY;
ALTER TABLE workspace_organizations ENABLE ROW LEVEL SECURITY;
ALTER TABLE workspace_organizations FORCE ROW LEVEL SECURITY;
CREATE POLICY ws_isolation ON workspace_organizations USING (workspace_id = nullif(current_setting('app.workspace_id', true), '')::uuid) WITH CHECK (workspace_id = nullif(current_setting('app.workspace_id', true), '')::uuid);
ALTER TABLE workspace_members ENABLE ROW LEVEL SECURITY;
ALTER TABLE workspace_members FORCE ROW LEVEL SECURITY;
CREATE POLICY ws_isolation ON workspace_members USING (workspace_id = nullif(current_setting('app.workspace_id', true), '')::uuid) WITH CHECK (workspace_id = nullif(current_setting('app.workspace_id', true), '')::uuid);
CREATE TRIGGER touch_updated_at BEFORE UPDATE ON organizations FOR EACH ROW EXECUTE FUNCTION set_updated_at();
CREATE TRIGGER touch_updated_at BEFORE UPDATE ON workspace_members FOR EACH ROW EXECUTE FUNCTION set_updated_at();

CREATE FUNCTION identity.trg_org_requires_cross_company() RETURNS trigger LANGUAGE plpgsql SET search_path = pg_catalog, public AS $f$
BEGIN
  IF to_jsonb(NEW) ->> 'workspace_id' IS NULL THEN
    RETURN NEW;
  END IF;
  IF to_jsonb(NEW) ->> TG_ARGV[0] IS NOT NULL AND NOT EXISTS (
    SELECT 1 FROM public.workspaces w WHERE w.id = (to_jsonb(NEW) ->> 'workspace_id')::uuid AND w.mode = 'cross_company') THEN
    RAISE EXCEPTION 'an organisation needs workspaces.mode = cross_company' USING ERRCODE = '23514';
  END IF;
  RETURN NEW;
END
$f$;
CREATE TRIGGER trg_member_org_cross_company BEFORE INSERT OR UPDATE OF organization_id ON workspace_members FOR EACH ROW EXECUTE FUNCTION identity.trg_org_requires_cross_company('organization_id');
CREATE TRIGGER trg_workspace_org_cross_company BEFORE INSERT ON workspace_organizations FOR EACH ROW EXECUTE FUNCTION identity.trg_org_requires_cross_company('organization_id');
CREATE TRIGGER trg_member_type_immutable BEFORE UPDATE ON workspace_members FOR EACH ROW EXECUTE FUNCTION identity.trg_immutable_member_type('member_type');

REVOKE ALL ON organizations, workspace_organizations, workspace_members FROM PUBLIC;
REVOKE ALL ON FUNCTION identity.trg_org_requires_cross_company() FROM PUBLIC;
GRANT SELECT ON organizations TO draqen_app;
GRANT SELECT ON workspace_organizations TO draqen_app;
GRANT SELECT ON workspace_members TO draqen_app;
GRANT INSERT ON workspace_members TO draqen_app;
GRANT UPDATE (role_id, status, customer_id, organization_id, title, expires_at, invited_by_id, joined_at, last_active_at, suspended_at, suspended_by_id, removed_at, removed_by_id, version, updated_at) ON workspace_members TO draqen_app;
