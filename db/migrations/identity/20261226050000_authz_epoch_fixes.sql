-- +module: identity
-- +phase: expand
-- Owner: F02 (uncounted follow-ups F02-authz-team-softdelete-epoch and F02-owner-missing-expiry), lane B.
-- 1. a second constraint trigger on teams, UPDATE OF deleted_at, runs the same trg_bump_authz_version('roles') function, so a team soft delete and its restore raise the roles epoch like archived_at does.
-- 2. identity.owner_missing ignores an owner member whose workspace_members.expires_at has passed, in the direct-role branch and in the assignment branch. The status check
--    ('active') already excludes pending, suspended, placeholder and removed members (members.status CHECK). Signature, STABLE, search_path pinning, REVOKE FROM PUBLIC and the
--    EXECUTE grant to draqen_app are unchanged (CREATE OR REPLACE keeps the grants and the owner of an existing function).
-- +goose Up
CREATE CONSTRAINT TRIGGER trg_bump_authz_version_deleted AFTER UPDATE OF deleted_at ON teams DEFERRABLE INITIALLY DEFERRED FOR EACH ROW EXECUTE FUNCTION identity.trg_bump_authz_version('roles');

CREATE OR REPLACE FUNCTION identity.owner_missing(p_ws uuid) RETURNS boolean LANGUAGE sql STABLE SET search_path = pg_catalog, public AS $f$
  SELECT NOT EXISTS (
    SELECT 1 FROM public.workspace_members m JOIN public.roles r ON r.workspace_id = m.workspace_id AND r.id = m.role_id
      WHERE m.workspace_id = p_ws AND m.status = 'active' AND (m.expires_at IS NULL OR m.expires_at > now()) AND r.system_key = 'owner' AND r.deleted_at IS NULL
    UNION ALL
    SELECT 1 FROM public.role_assignments a JOIN public.roles r ON r.workspace_id = a.workspace_id AND r.id = a.role_id
      JOIN public.workspace_members m ON m.workspace_id = a.workspace_id AND m.user_id = a.user_id
      WHERE a.workspace_id = p_ws AND a.subject_type = 'user' AND a.scope_type = 'workspace' AND a.revoked_at IS NULL AND (a.expires_at IS NULL OR a.expires_at > now())
        AND r.system_key = 'owner' AND r.deleted_at IS NULL AND m.status = 'active' AND (m.expires_at IS NULL OR m.expires_at > now()))
$f$;

REVOKE ALL ON FUNCTION identity.owner_missing(uuid) FROM PUBLIC;
GRANT EXECUTE ON FUNCTION identity.owner_missing(uuid) TO draqen_app;

-- 3. trg_ensure_owner_exists: "was an effective owner" uses the same expiry rule as owner_missing, so an update of an owner that had already expired (last_active_at, title) is not blocked,
--    while a change that removes or expires an effective owner is. Body otherwise as in 20261210041100.
CREATE OR REPLACE FUNCTION identity.trg_ensure_owner_exists() RETURNS trigger LANGUAGE plpgsql SET search_path = pg_catalog, public AS $f$
DECLARE
  v_old jsonb := to_jsonb(OLD);
  v_ws uuid := (v_old ->> 'workspace_id')::uuid;
  v_was boolean;
BEGIN
  v_was := CASE TG_TABLE_NAME
    WHEN 'workspace_members' THEN v_old ->> 'status' = 'active' AND (v_old ->> 'expires_at' IS NULL OR (v_old ->> 'expires_at')::timestamptz > now())
      AND EXISTS (SELECT 1 FROM public.roles r WHERE r.workspace_id = v_ws AND r.id = (v_old ->> 'role_id')::uuid AND r.system_key = 'owner')
    WHEN 'roles' THEN v_old ->> 'system_key' = 'owner' AND v_old ->> 'deleted_at' IS NULL
    ELSE v_old ->> 'revoked_at' IS NULL AND v_old ->> 'subject_type' = 'user' AND v_old ->> 'scope_type' = 'workspace'
      AND (v_old ->> 'expires_at' IS NULL OR (v_old ->> 'expires_at')::timestamptz > now())
      AND EXISTS (SELECT 1 FROM public.roles r WHERE r.workspace_id = v_ws AND r.id = (v_old ->> 'role_id')::uuid AND r.system_key = 'owner')
  END;
  IF v_was AND EXISTS (SELECT 1 FROM public.workspaces w WHERE w.id = v_ws AND w.status IN ('active', 'suspended')) AND identity.owner_missing(v_ws) THEN
    RAISE EXCEPTION 'a workspace needs at least one active owner' USING ERRCODE = '23514';
  END IF;
  RETURN NULL;
END
$f$;

REVOKE ALL ON FUNCTION identity.trg_ensure_owner_exists() FROM PUBLIC;
