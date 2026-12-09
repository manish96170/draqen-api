-- +module: identity
-- +phase: expand
-- Owner: F02 (F02-48, step 13). trg_bump_authz_version on the tables of data-model 01 section 3.1.2, trg_ensure_owner_exists and the protected atom triggers.
-- As built (F00-U66) the epochs are rows of the platform table authz_epochs: the workspace row (nil subject) carries roles_epoch, every member row carries its
-- authz_epoch. The row level trigger function identity.bump_authz_epochs raises the right row once per transaction, with the same guard as the Go helper
-- (bumped_mark compared with ops.authz_txmark), so a trigger bump and an authzepoch.Bump of the same transaction never raise a row twice. Mode roles bumps the
-- workspace row (roles, role_permissions, groups, team structure, team_closure, organization_grants, workspaces.security_policy); mode subject bumps the member
-- row of the changed user (workspace_members role, status, type, expiry, customer and organisation columns, team_members, group_members, elevations);
-- role_assignments and issue_shares bump the member, or the workspace row when the grantee is a group or a customer organisation. OPEN: the Go helper refuses a call
-- that would lock a member row below one already raised (ErrOutOfOrder), and a row level trigger raises rows in statement order; the unit of the F02 services
-- decides whether the trigger stays the backstop or the services call Bump first. workspaces.roles_epoch and workspace_members.authz_epoch do not exist (a test forbids a second source).
-- trg_ensure_owner_exists is a deferred constraint trigger on workspace_members, roles and role_assignments: it fails the commit when a change removed an active owner and
-- no active owner (base role or workspace scope assignment) is left, unless the workspace is pending_deletion or deleted. trg_rp_protected and trg_role_protected keep
-- the protected atoms allowed for the owner role and the owner role undeleted.
-- +goose Up

CREATE FUNCTION identity.bump_authz_epochs() RETURNS trigger LANGUAGE plpgsql SET search_path = pg_catalog AS $f$
DECLARE
  rec jsonb;
  ws uuid;
  subj uuid;
BEGIN
  IF TG_OP = 'DELETE' THEN
    rec := to_jsonb(OLD);
  ELSE
    rec := to_jsonb(NEW);
  END IF;
  IF TG_ARGV[0] = 'workspace' THEN
    ws := (rec ->> 'id')::uuid;
  ELSE
    ws := (rec ->> 'workspace_id')::uuid;
  END IF;
  subj := CASE WHEN TG_ARGV[0] IN ('subject', 'subject_or_roles') THEN (rec ->> TG_ARGV[1])::uuid END;
  IF subj IS NULL THEN
    subj := '00000000-0000-0000-0000-000000000000'::uuid;
  END IF;
  INSERT INTO public.authz_epochs (workspace_id, subject_id) VALUES (ws, subj)
    ON CONFLICT (workspace_id, subject_id) DO UPDATE SET authz_epoch = public.authz_epochs.authz_epoch + 1
    WHERE public.authz_epochs.bumped_mark IS DISTINCT FROM ops.authz_txmark();
  RETURN NULL;
END
$f$;

CREATE FUNCTION identity.owner_count(p_ws uuid) RETURNS bigint LANGUAGE sql STABLE SET search_path = pg_catalog AS $f$
  SELECT count(DISTINCT m.user_id) FROM public.workspace_members m
  WHERE m.workspace_id = p_ws AND m.status = 'active' AND (
    EXISTS (SELECT 1 FROM public.roles r WHERE r.workspace_id = m.workspace_id AND r.id = m.role_id AND r.system_key = 'owner' AND r.deleted_at IS NULL)
    OR EXISTS (SELECT 1 FROM public.role_assignments a JOIN public.roles r ON r.workspace_id = a.workspace_id AND r.id = a.role_id
      WHERE a.workspace_id = m.workspace_id AND a.user_id = m.user_id AND a.subject_type = 'user' AND a.scope_type = 'workspace' AND a.revoked_at IS NULL
        AND (a.expires_at IS NULL OR a.expires_at > now()) AND r.system_key = 'owner' AND r.deleted_at IS NULL))
$f$;

CREATE FUNCTION identity.ensure_owner_exists() RETURNS trigger LANGUAGE plpgsql SET search_path = pg_catalog AS $f$
DECLARE
  was_owner boolean;
  st text;
BEGIN
  SELECT w.status INTO st FROM public.workspaces w WHERE w.id = OLD.workspace_id;
  IF st IS NULL OR st IN ('pending_deletion', 'deleted') THEN
    RETURN NULL;
  END IF;
  IF TG_TABLE_NAME = 'roles' THEN
    was_owner := OLD.system_key = 'owner';
  ELSIF TG_TABLE_NAME = 'workspace_members' THEN
    was_owner := OLD.status = 'active' AND EXISTS (SELECT 1 FROM public.roles r WHERE r.workspace_id = OLD.workspace_id AND r.id = OLD.role_id AND r.system_key = 'owner');
  ELSE
    was_owner := EXISTS (SELECT 1 FROM public.roles r WHERE r.workspace_id = OLD.workspace_id AND r.id = OLD.role_id AND r.system_key = 'owner');
  END IF;
  IF was_owner AND identity.owner_count(OLD.workspace_id) = 0 THEN
    RAISE EXCEPTION 'a workspace keeps at least one active owner' USING ERRCODE = '23514';
  END IF;
  RETURN NULL;
END
$f$;

CREATE FUNCTION identity.protected_owner_cell(p_ws uuid, p_role uuid, p_permission text) RETURNS boolean LANGUAGE sql STABLE SET search_path = pg_catalog AS $f$
  SELECT EXISTS (SELECT 1 FROM public.roles r WHERE r.workspace_id = p_ws AND r.id = p_role AND r.system_key = 'owner')
    AND coalesce((identity.atom_row(p_permission)).is_protected, false)
    AND coalesce((SELECT w.status NOT IN ('pending_deletion', 'deleted') FROM public.workspaces w WHERE w.id = p_ws), false)
$f$;

CREATE FUNCTION identity.rp_protected() RETURNS trigger LANGUAGE plpgsql SET search_path = pg_catalog AS $f$
BEGIN
  IF TG_OP IN ('UPDATE', 'DELETE') AND OLD.effect = 'allow' AND OLD.scope_type = 'workspace'
      AND (TG_OP = 'DELETE' OR NEW.effect <> 'allow' OR NEW.permission <> OLD.permission OR NEW.role_id <> OLD.role_id OR NEW.scope_type <> 'workspace')
      AND identity.protected_owner_cell(OLD.workspace_id, OLD.role_id, OLD.permission) THEN
    RAISE EXCEPTION 'a protected atom stays allowed for the owner role' USING ERRCODE = '23514';
  END IF;
  IF TG_OP IN ('INSERT', 'UPDATE') AND NEW.effect = 'deny' AND identity.protected_owner_cell(NEW.workspace_id, NEW.role_id, NEW.permission) THEN
    RAISE EXCEPTION 'a protected atom cannot be denied to the owner role' USING ERRCODE = '23514';
  END IF;
  IF TG_OP = 'DELETE' THEN
    RETURN OLD;
  END IF;
  RETURN NEW;
END
$f$;

CREATE FUNCTION identity.role_protected() RETURNS trigger LANGUAGE plpgsql SET search_path = pg_catalog AS $f$
BEGIN
  IF OLD.is_protected AND (TG_OP = 'DELETE' OR (NEW.deleted_at IS NOT NULL AND OLD.deleted_at IS NULL))
      AND coalesce((SELECT w.status NOT IN ('pending_deletion', 'deleted') FROM public.workspaces w WHERE w.id = OLD.workspace_id), false) THEN
    RAISE EXCEPTION 'a protected role is not deleted' USING ERRCODE = '23514';
  END IF;
  IF TG_OP = 'DELETE' THEN
    RETURN OLD;
  END IF;
  RETURN NEW;
END
$f$;

REVOKE ALL ON FUNCTION identity.bump_authz_epochs(), identity.owner_count(uuid), identity.ensure_owner_exists(), identity.protected_owner_cell(uuid, uuid, text),
  identity.rp_protected(), identity.role_protected() FROM PUBLIC;
GRANT EXECUTE ON FUNCTION identity.owner_count(uuid), identity.protected_owner_cell(uuid, uuid, text) TO draqen_app;

CREATE TRIGGER trg_bump_authz_version AFTER INSERT OR UPDATE OR DELETE ON roles FOR EACH ROW EXECUTE FUNCTION identity.bump_authz_epochs('roles');
CREATE TRIGGER trg_bump_authz_version AFTER INSERT OR UPDATE OR DELETE ON role_permissions FOR EACH ROW EXECUTE FUNCTION identity.bump_authz_epochs('roles');
CREATE TRIGGER trg_bump_authz_version AFTER INSERT OR UPDATE OR DELETE ON groups FOR EACH ROW EXECUTE FUNCTION identity.bump_authz_epochs('roles');
CREATE TRIGGER trg_bump_authz_version AFTER INSERT OR UPDATE OR DELETE ON team_closure FOR EACH ROW EXECUTE FUNCTION identity.bump_authz_epochs('roles');
CREATE TRIGGER trg_bump_authz_version AFTER INSERT OR UPDATE OR DELETE ON organization_grants FOR EACH ROW EXECUTE FUNCTION identity.bump_authz_epochs('roles');
CREATE TRIGGER trg_bump_authz_version AFTER INSERT OR DELETE ON teams FOR EACH ROW EXECUTE FUNCTION identity.bump_authz_epochs('roles');
CREATE TRIGGER trg_bump_authz_version_cols AFTER UPDATE OF parent_team_id, is_private, archived_at, organization_id ON teams FOR EACH ROW EXECUTE FUNCTION identity.bump_authz_epochs('roles');
CREATE TRIGGER trg_bump_authz_version AFTER INSERT OR DELETE ON workspace_members FOR EACH ROW EXECUTE FUNCTION identity.bump_authz_epochs('subject', 'user_id');
CREATE TRIGGER trg_bump_authz_version_cols AFTER UPDATE OF role_id, status, member_type, expires_at, customer_id, organization_id ON workspace_members FOR EACH ROW EXECUTE FUNCTION identity.bump_authz_epochs('subject', 'user_id');
CREATE TRIGGER trg_bump_authz_version AFTER INSERT OR UPDATE OR DELETE ON role_assignments FOR EACH ROW EXECUTE FUNCTION identity.bump_authz_epochs('subject_or_roles', 'user_id');
CREATE TRIGGER trg_bump_authz_version AFTER INSERT OR UPDATE OR DELETE ON group_members FOR EACH ROW EXECUTE FUNCTION identity.bump_authz_epochs('subject', 'user_id');
CREATE TRIGGER trg_bump_authz_version AFTER INSERT OR UPDATE OR DELETE ON team_members FOR EACH ROW EXECUTE FUNCTION identity.bump_authz_epochs('subject', 'user_id');
CREATE TRIGGER trg_bump_authz_version AFTER INSERT OR UPDATE OR DELETE ON elevations FOR EACH ROW EXECUTE FUNCTION identity.bump_authz_epochs('subject', 'user_id');
CREATE TRIGGER trg_bump_authz_version AFTER INSERT OR UPDATE OR DELETE ON issue_shares FOR EACH ROW EXECUTE FUNCTION identity.bump_authz_epochs('subject_or_roles', 'user_id');
CREATE TRIGGER trg_bump_authz_version AFTER UPDATE OF security_policy ON workspaces FOR EACH ROW EXECUTE FUNCTION identity.bump_authz_epochs('workspace');

CREATE CONSTRAINT TRIGGER trg_ensure_owner_exists AFTER UPDATE OR DELETE ON workspace_members DEFERRABLE INITIALLY DEFERRED FOR EACH ROW EXECUTE FUNCTION identity.ensure_owner_exists();
CREATE CONSTRAINT TRIGGER trg_ensure_owner_exists AFTER UPDATE OR DELETE ON roles DEFERRABLE INITIALLY DEFERRED FOR EACH ROW EXECUTE FUNCTION identity.ensure_owner_exists();
CREATE CONSTRAINT TRIGGER trg_ensure_owner_exists AFTER UPDATE OR DELETE ON role_assignments DEFERRABLE INITIALLY DEFERRED FOR EACH ROW EXECUTE FUNCTION identity.ensure_owner_exists();
CREATE TRIGGER trg_rp_protected BEFORE INSERT OR UPDATE OR DELETE ON role_permissions FOR EACH ROW EXECUTE FUNCTION identity.rp_protected();
CREATE TRIGGER trg_role_protected BEFORE UPDATE OF deleted_at OR DELETE ON roles FOR EACH ROW EXECUTE FUNCTION identity.role_protected();
