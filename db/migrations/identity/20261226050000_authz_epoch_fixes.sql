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
