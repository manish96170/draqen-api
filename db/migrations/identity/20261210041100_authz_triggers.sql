-- +module: identity
-- +phase: expand
-- Owner: F02 (F02-48, data-model 01 section 9 step 13). trg_bump_authz_version (3.1.2), trg_ensure_owner_exists (4.1) and the role_permissions triggers
-- trg_rp_atom_valid, trg_rp_member_type, trg_rp_scope_applicable and trg_rp_protected (3.17).
-- Epochs (DEC-2): the authoritative epochs live in the platform table authz_epochs (migration 20260101000610, row of the nil subject = roles_epoch of the workspace, row of a
-- user = authz_epoch of the member); the columns workspaces.roles_epoch and workspace_members.authz_epoch of the data model are not created (see the first file;
-- a platform test forbids them). trg_bump_authz_version is the BACKSTOP of the service (authzepoch.Bump): it is a
-- DEFERRED constraint trigger, so it fires at COMMIT, after the service has raised its rows in lock-order. A row already raised in the transaction is skipped
-- (bumped_mark = ops.authz_txmark()), so a change that the service bumped is bumped once; a change the service forgot is bumped at commit, workspace row first and member
-- rows ascending, which keeps the lock order of step 7. Roles epoch: roles, role_permissions, groups, team_closure, teams (structure columns), workspaces.security_policy.
-- Member epoch: workspace_members (role, status, type, expiry, customer, organisation), role_assignments (a group assignment raises every member of the group), group_members,
-- team_members, elevations, issue_shares (a customer share raises every member of that customer).
-- trg_ensure_owner_exists is a deferred constraint trigger too, so a transfer adds the new owner first. It fires only when the old row WAS an active owner (member, owner role or
-- workspace-scope owner assignment) and refuses the commit when the workspace has no active owner left, unless the workspace is pending deletion or deleted or already gone.
-- The role_permissions triggers read permission_atoms (loaded by the deployment from the catalogue); a field atom is validated by its pattern row only: the existence of the
-- field key (custom_field_defs) cannot be checked until the config module exists (OPEN item of the PR).
-- Grants: no table privilege here; EXECUTE on the helper functions for draqen_app, the trigger functions are not callable by any role.
-- +goose Up
CREATE FUNCTION identity.trg_bump_authz_version() RETURNS trigger LANGUAGE plpgsql SET search_path = pg_catalog, public AS $f$
DECLARE
  v_new jsonb := CASE WHEN TG_OP = 'DELETE' THEN NULL ELSE to_jsonb(NEW) END;
  v_old jsonb := CASE WHEN TG_OP = 'INSERT' THEN NULL ELSE to_jsonb(OLD) END;
  v_both jsonb[] := ARRAY[v_new, v_old];
  v_ws uuid;
  v_users uuid[];
BEGIN
  v_ws := CASE WHEN TG_ARGV[0] = 'workspace' THEN coalesce(v_new ->> 'id', v_old ->> 'id') ELSE coalesce(v_new ->> 'workspace_id', v_old ->> 'workspace_id') END::uuid;
  IF TG_ARGV[0] = 'user' THEN
    SELECT array_agg(DISTINCT (j ->> 'user_id')::uuid) INTO v_users FROM unnest(v_both) AS j;
  ELSIF TG_ARGV[0] = 'assignment' THEN
    SELECT array_agg(DISTINCT s.u) INTO v_users FROM (
      SELECT (j ->> 'user_id')::uuid AS u FROM unnest(v_both) AS j WHERE j ->> 'subject_type' = 'user'
      UNION
      SELECT gm.user_id FROM unnest(v_both) AS j JOIN public.group_members gm ON gm.workspace_id = v_ws AND gm.group_id = (j ->> 'group_id')::uuid WHERE j ->> 'subject_type' = 'group') s;
  ELSIF TG_ARGV[0] = 'share' THEN
    SELECT array_agg(DISTINCT s.u) INTO v_users FROM (
      SELECT (j ->> 'user_id')::uuid AS u FROM unnest(v_both) AS j
      UNION
      SELECT m.user_id FROM unnest(v_both) AS j JOIN public.workspace_members m ON m.workspace_id = v_ws AND m.customer_id = (j ->> 'customer_id')::uuid) s;
  END IF;
  IF TG_ARGV[0] IN ('roles', 'workspace') THEN
    INSERT INTO public.authz_epochs (workspace_id, subject_id) VALUES (v_ws, '00000000-0000-0000-0000-000000000000'::uuid)
      ON CONFLICT (workspace_id, subject_id) DO UPDATE SET authz_epoch = authz_epochs.authz_epoch + 1 WHERE authz_epochs.bumped_mark <> ops.authz_txmark();
  END IF;
  IF v_users IS NOT NULL THEN
    INSERT INTO public.authz_epochs (workspace_id, subject_id) SELECT v_ws, u FROM (SELECT DISTINCT x AS u FROM unnest(v_users) AS x WHERE x IS NOT NULL ORDER BY x) AS s ORDER BY u
      ON CONFLICT (workspace_id, subject_id) DO UPDATE SET authz_epoch = authz_epochs.authz_epoch + 1 WHERE authz_epochs.bumped_mark <> ops.authz_txmark();
  END IF;
  RETURN NULL;
END
$f$;

CREATE CONSTRAINT TRIGGER trg_bump_authz_version AFTER INSERT OR UPDATE OR DELETE ON roles DEFERRABLE INITIALLY DEFERRED FOR EACH ROW EXECUTE FUNCTION identity.trg_bump_authz_version('roles');
CREATE CONSTRAINT TRIGGER trg_bump_authz_version AFTER INSERT OR UPDATE OR DELETE ON role_permissions DEFERRABLE INITIALLY DEFERRED FOR EACH ROW EXECUTE FUNCTION identity.trg_bump_authz_version('roles');
CREATE CONSTRAINT TRIGGER trg_bump_authz_version AFTER INSERT OR UPDATE OR DELETE ON groups DEFERRABLE INITIALLY DEFERRED FOR EACH ROW EXECUTE FUNCTION identity.trg_bump_authz_version('roles');
CREATE CONSTRAINT TRIGGER trg_bump_authz_version AFTER INSERT OR UPDATE OR DELETE ON team_closure DEFERRABLE INITIALLY DEFERRED FOR EACH ROW EXECUTE FUNCTION identity.trg_bump_authz_version('roles');
CREATE CONSTRAINT TRIGGER trg_bump_authz_version AFTER INSERT OR DELETE OR UPDATE OF parent_team_id, is_private, archived_at, organization_id ON teams DEFERRABLE INITIALLY DEFERRED FOR EACH ROW EXECUTE FUNCTION identity.trg_bump_authz_version('roles');
CREATE CONSTRAINT TRIGGER trg_bump_authz_version AFTER UPDATE OF security_policy ON workspaces DEFERRABLE INITIALLY DEFERRED FOR EACH ROW EXECUTE FUNCTION identity.trg_bump_authz_version('workspace');
CREATE CONSTRAINT TRIGGER trg_bump_authz_version AFTER INSERT OR DELETE OR UPDATE OF role_id, status, member_type, expires_at, customer_id, organization_id ON workspace_members DEFERRABLE INITIALLY DEFERRED FOR EACH ROW EXECUTE FUNCTION identity.trg_bump_authz_version('user');
CREATE CONSTRAINT TRIGGER trg_bump_authz_version AFTER INSERT OR UPDATE OR DELETE ON role_assignments DEFERRABLE INITIALLY DEFERRED FOR EACH ROW EXECUTE FUNCTION identity.trg_bump_authz_version('assignment');
CREATE CONSTRAINT TRIGGER trg_bump_authz_version AFTER INSERT OR UPDATE OR DELETE ON group_members DEFERRABLE INITIALLY DEFERRED FOR EACH ROW EXECUTE FUNCTION identity.trg_bump_authz_version('user');
CREATE CONSTRAINT TRIGGER trg_bump_authz_version AFTER INSERT OR UPDATE OR DELETE ON team_members DEFERRABLE INITIALLY DEFERRED FOR EACH ROW EXECUTE FUNCTION identity.trg_bump_authz_version('user');
CREATE CONSTRAINT TRIGGER trg_bump_authz_version AFTER INSERT OR UPDATE OR DELETE ON elevations DEFERRABLE INITIALLY DEFERRED FOR EACH ROW EXECUTE FUNCTION identity.trg_bump_authz_version('user');
CREATE CONSTRAINT TRIGGER trg_bump_authz_version AFTER INSERT OR UPDATE OR DELETE ON issue_shares DEFERRABLE INITIALLY DEFERRED FOR EACH ROW EXECUTE FUNCTION identity.trg_bump_authz_version('share');

CREATE FUNCTION identity.owner_missing(p_ws uuid) RETURNS boolean LANGUAGE sql STABLE SET search_path = pg_catalog, public AS $f$
  SELECT NOT EXISTS (
    SELECT 1 FROM public.workspace_members m JOIN public.roles r ON r.workspace_id = m.workspace_id AND r.id = m.role_id
      WHERE m.workspace_id = p_ws AND m.status = 'active' AND r.system_key = 'owner' AND r.deleted_at IS NULL
    UNION ALL
    SELECT 1 FROM public.role_assignments a JOIN public.roles r ON r.workspace_id = a.workspace_id AND r.id = a.role_id
      JOIN public.workspace_members m ON m.workspace_id = a.workspace_id AND m.user_id = a.user_id
      WHERE a.workspace_id = p_ws AND a.subject_type = 'user' AND a.scope_type = 'workspace' AND a.revoked_at IS NULL AND (a.expires_at IS NULL OR a.expires_at > now())
        AND r.system_key = 'owner' AND r.deleted_at IS NULL AND m.status = 'active')
$f$;

CREATE FUNCTION identity.trg_ensure_owner_exists() RETURNS trigger LANGUAGE plpgsql SET search_path = pg_catalog, public AS $f$
DECLARE
  v_old jsonb := to_jsonb(OLD);
  v_ws uuid := (v_old ->> 'workspace_id')::uuid;
  v_was boolean;
BEGIN
  v_was := CASE TG_TABLE_NAME
    WHEN 'workspace_members' THEN v_old ->> 'status' = 'active' AND EXISTS (SELECT 1 FROM public.roles r WHERE r.workspace_id = v_ws AND r.id = (v_old ->> 'role_id')::uuid AND r.system_key = 'owner')
    WHEN 'roles' THEN v_old ->> 'system_key' = 'owner' AND v_old ->> 'deleted_at' IS NULL
    ELSE v_old ->> 'revoked_at' IS NULL AND v_old ->> 'subject_type' = 'user' AND v_old ->> 'scope_type' = 'workspace'
      AND EXISTS (SELECT 1 FROM public.roles r WHERE r.workspace_id = v_ws AND r.id = (v_old ->> 'role_id')::uuid AND r.system_key = 'owner')
  END;
  IF v_was AND EXISTS (SELECT 1 FROM public.workspaces w WHERE w.id = v_ws AND w.status IN ('active', 'suspended')) AND identity.owner_missing(v_ws) THEN
    RAISE EXCEPTION 'a workspace needs at least one active owner' USING ERRCODE = '23514';
  END IF;
  RETURN NULL;
END
$f$;
CREATE CONSTRAINT TRIGGER trg_ensure_owner_exists AFTER UPDATE OR DELETE ON workspace_members DEFERRABLE INITIALLY DEFERRED FOR EACH ROW EXECUTE FUNCTION identity.trg_ensure_owner_exists();
CREATE CONSTRAINT TRIGGER trg_ensure_owner_exists AFTER UPDATE OR DELETE ON roles DEFERRABLE INITIALLY DEFERRED FOR EACH ROW EXECUTE FUNCTION identity.trg_ensure_owner_exists();
CREATE CONSTRAINT TRIGGER trg_ensure_owner_exists AFTER UPDATE OR DELETE ON role_assignments DEFERRABLE INITIALLY DEFERRED FOR EACH ROW EXECUTE FUNCTION identity.trg_ensure_owner_exists();

CREATE FUNCTION identity.atom_for(p_permission text) RETURNS public.permission_atoms LANGUAGE sql STABLE SET search_path = pg_catalog, public AS $f$
  SELECT a.* FROM public.permission_atoms a WHERE (a.kind = 'static' AND a.atom = p_permission) OR (a.kind = 'pattern' AND p_permission ~ a.pattern_regex) ORDER BY (a.kind = 'static') DESC LIMIT 1
$f$;

CREATE FUNCTION identity.trg_rp_atom_valid() RETURNS trigger LANGUAGE plpgsql SET search_path = pg_catalog, public AS $f$
DECLARE
  v public.permission_atoms := identity.atom_for(NEW.permission);
BEGIN
  IF v.atom IS NULL OR v.is_instance OR v.is_baseline THEN
    RAISE EXCEPTION 'unknown_permission_atom: % is not a grantable atom', NEW.permission USING ERRCODE = '23514';
  END IF;
  RETURN NEW;
END
$f$;
CREATE TRIGGER trg_rp_atom_valid BEFORE INSERT OR UPDATE OF permission ON role_permissions FOR EACH ROW EXECUTE FUNCTION identity.trg_rp_atom_valid();

CREATE FUNCTION identity.trg_rp_member_type() RETURNS trigger LANGUAGE plpgsql SET search_path = pg_catalog, public AS $f$
DECLARE
  v public.permission_atoms := identity.atom_for(NEW.permission);
BEGIN
  IF NEW.workspace_id IS NULL THEN
    RETURN NEW;
  END IF;
  IF NEW.effect = 'allow' AND NOT EXISTS (SELECT 1 FROM public.roles r WHERE r.workspace_id = NEW.workspace_id AND r.id = NEW.role_id AND r.member_type = ANY (v.allowed_member_types)) THEN
    RAISE EXCEPTION 'member_type_ceiling: % cannot be allowed for this role', NEW.permission USING ERRCODE = '23514';
  END IF;
  RETURN NEW;
END
$f$;
CREATE TRIGGER trg_rp_member_type BEFORE INSERT OR UPDATE OF permission, effect, role_id ON role_permissions FOR EACH ROW EXECUTE FUNCTION identity.trg_rp_member_type();

CREATE FUNCTION identity.trg_rp_scope_applicable() RETURNS trigger LANGUAGE plpgsql SET search_path = pg_catalog, public AS $f$
DECLARE
  v public.permission_atoms := identity.atom_for(NEW.permission);
BEGIN
  IF NEW.workspace_id IS NULL THEN
    RETURN NEW;
  END IF;
  IF NEW.scope_type <> 'workspace' AND NOT (NEW.scope_type = ANY (v.applicable_scopes)) THEN
    RAISE EXCEPTION '% does not apply at scope %', NEW.permission, NEW.scope_type USING ERRCODE = '23514';
  END IF;
  IF NOT identity.scope_target_exists(NEW.workspace_id, NEW.scope_type, NEW.scope_id) THEN
    RAISE EXCEPTION 'the scope target does not exist in this workspace' USING ERRCODE = '23503';
  END IF;
  RETURN NEW;
END
$f$;
CREATE TRIGGER trg_rp_scope_applicable BEFORE INSERT OR UPDATE OF permission, scope_type, scope_id ON role_permissions FOR EACH ROW EXECUTE FUNCTION identity.trg_rp_scope_applicable();

CREATE FUNCTION identity.trg_rp_protected() RETURNS trigger LANGUAGE plpgsql SET search_path = pg_catalog, public AS $f$
DECLARE
  v_old jsonb := CASE WHEN TG_OP = 'INSERT' THEN NULL ELSE to_jsonb(OLD) END;
  v_new jsonb := CASE WHEN TG_OP = 'DELETE' THEN NULL ELSE to_jsonb(NEW) END;
  v_row jsonb := coalesce(v_old, v_new);
  v_was public.permission_atoms := identity.atom_for(v_old ->> 'permission');
  v_is public.permission_atoms := identity.atom_for(v_new ->> 'permission');
BEGIN
  IF EXISTS (SELECT 1 FROM public.roles r WHERE r.workspace_id = (v_row ->> 'workspace_id')::uuid AND r.id = (v_row ->> 'role_id')::uuid AND r.system_key = 'owner')
    AND ((v_is.is_protected AND v_new ->> 'effect' = 'deny')
      OR (v_was.is_protected AND (TG_OP = 'DELETE' OR v_new ->> 'effect' = 'deny' OR v_new ->> 'permission' <> v_old ->> 'permission'))) THEN
    RAISE EXCEPTION 'the owner role keeps the protected atom %', v_row ->> 'permission' USING ERRCODE = '23514';
  END IF;
  IF TG_OP = 'DELETE' THEN
    RETURN OLD;
  END IF;
  RETURN NEW;
END
$f$;
CREATE TRIGGER trg_rp_protected BEFORE INSERT OR UPDATE OR DELETE ON role_permissions FOR EACH ROW EXECUTE FUNCTION identity.trg_rp_protected();

REVOKE ALL ON FUNCTION identity.trg_bump_authz_version(), identity.trg_ensure_owner_exists(), identity.trg_rp_atom_valid(), identity.trg_rp_member_type(), identity.trg_rp_scope_applicable(), identity.trg_rp_protected() FROM PUBLIC;
REVOKE ALL ON FUNCTION identity.owner_missing(uuid), identity.atom_for(text) FROM PUBLIC;
GRANT EXECUTE ON FUNCTION identity.owner_missing(uuid), identity.atom_for(text) TO draqen_app;
