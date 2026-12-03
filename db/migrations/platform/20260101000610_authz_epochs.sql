-- +module: platform
-- +phase: expand
-- Owner: F00 (U66, DEC-2). Segmented authorization epochs: roles_epoch (shared by many subjects, one row per workspace) and authz_epoch (one row per
-- member). app.set_context returns the pair of the context workspace and user in the same round trip. The identity tables (workspaces, workspace_members)
-- do not exist yet, so the epochs live in two platform tables written only by internal/platform/authzepoch (the bump statements, lock-order step 7).
-- A missing row reads as 0, the documented "not loaded" value of reqctx.Epochs that no cache stores or serves under. Epochs never decrease (trigger).
-- app.set_context is owned by draqen_definer after 20260101000500, so the migration role can neither redefine nor re-grant it. The body is replaced
-- through SET LOCAL ROLE draqen_definer (which the migration role holds SET-only); CREATE on schema app is lent for that statement and taken back.
-- CREATE OR REPLACE keeps the owner and the EXECUTE grants of draqen_app and draqen_worker. No privilege on these tables for any other role.
-- +goose Up
CREATE TABLE authz_roles_epochs (
  workspace_id uuid PRIMARY KEY,
  id uuid NOT NULL DEFAULT gen_random_uuid(),
  roles_epoch bigint NOT NULL DEFAULT 1 CHECK (roles_epoch > 0),
  UNIQUE (workspace_id, id)
) WITH (fillfactor = 50, autovacuum_vacuum_scale_factor = 0, autovacuum_vacuum_threshold = 200);

CREATE TABLE authz_subject_epochs (
  workspace_id uuid NOT NULL,
  user_id uuid NOT NULL,
  id uuid NOT NULL DEFAULT gen_random_uuid(),
  authz_epoch bigint NOT NULL DEFAULT 1 CHECK (authz_epoch > 0),
  PRIMARY KEY (workspace_id, user_id),
  UNIQUE (workspace_id, id)
) WITH (fillfactor = 50, autovacuum_vacuum_scale_factor = 0, autovacuum_vacuum_threshold = 200);

ALTER TABLE authz_roles_epochs ENABLE ROW LEVEL SECURITY;
ALTER TABLE authz_roles_epochs FORCE ROW LEVEL SECURITY;
CREATE POLICY ws_isolation ON authz_roles_epochs USING (workspace_id = nullif(current_setting('app.workspace_id', true), '')::uuid) WITH CHECK (workspace_id = nullif(current_setting('app.workspace_id', true), '')::uuid);
ALTER TABLE authz_subject_epochs ENABLE ROW LEVEL SECURITY;
ALTER TABLE authz_subject_epochs FORCE ROW LEVEL SECURITY;
CREATE POLICY ws_isolation ON authz_subject_epochs USING (workspace_id = nullif(current_setting('app.workspace_id', true), '')::uuid) WITH CHECK (workspace_id = nullif(current_setting('app.workspace_id', true), '')::uuid);

-- an epoch that goes back could make a cache serve a revoked allow: refused even for the writer that holds the UPDATE privilege (a row is never deleted, so a
-- lower value cannot come back through delete and insert; the starting value of a new row is chosen by the writer and is any positive number)
CREATE FUNCTION ops.roles_epoch_must_grow() RETURNS trigger LANGUAGE plpgsql SET search_path = pg_catalog AS $f$
BEGIN
  IF NEW.roles_epoch < OLD.roles_epoch THEN
    RAISE EXCEPTION 'authorization epochs never decrease' USING ERRCODE = '23514';
  END IF;
  RETURN NEW;
END
$f$;
CREATE FUNCTION ops.authz_epoch_must_grow() RETURNS trigger LANGUAGE plpgsql SET search_path = pg_catalog AS $f$
BEGIN
  IF NEW.authz_epoch < OLD.authz_epoch THEN
    RAISE EXCEPTION 'authorization epochs never decrease' USING ERRCODE = '23514';
  END IF;
  RETURN NEW;
END
$f$;
REVOKE ALL ON FUNCTION ops.roles_epoch_must_grow(), ops.authz_epoch_must_grow() FROM PUBLIC;
CREATE TRIGGER epoch_must_grow BEFORE UPDATE ON authz_roles_epochs FOR EACH ROW EXECUTE FUNCTION ops.roles_epoch_must_grow();
CREATE TRIGGER epoch_must_grow BEFORE UPDATE ON authz_subject_epochs FOR EACH ROW EXECUTE FUNCTION ops.authz_epoch_must_grow();

REVOKE ALL ON authz_roles_epochs, authz_subject_epochs FROM PUBLIC;
GRANT SELECT, INSERT (workspace_id, id, roles_epoch), UPDATE (roles_epoch) ON authz_roles_epochs TO draqen_app;
GRANT SELECT, INSERT (workspace_id, user_id, id, authz_epoch), UPDATE (authz_epoch) ON authz_subject_epochs TO draqen_app;
GRANT SELECT ON authz_roles_epochs, authz_subject_epochs TO draqen_definer;

GRANT CREATE ON SCHEMA app TO draqen_definer;
SET LOCAL ROLE draqen_definer;
CREATE OR REPLACE FUNCTION app.set_context(p_ws uuid, p_user uuid, p_member_type text, p_actor_type text, p_view_as uuid DEFAULT NULL, p_is_admin boolean DEFAULT false)
RETURNS TABLE (roles_epoch bigint, authz_epoch bigint) LANGUAGE plpgsql VOLATILE SECURITY DEFINER SET search_path = pg_catalog AS $f$
BEGIN
  IF p_ws = '00000000-0000-0000-0000-000000000000'::uuid THEN
    RAISE EXCEPTION 'app.set_context: the nil workspace is not a tenant' USING ERRCODE = '22023';
  END IF;
  IF p_member_type IS NULL OR p_member_type NOT IN ('internal', 'customer', 'guest') THEN
    RAISE EXCEPTION 'app.set_context: unknown member type' USING ERRCODE = '22023';
  END IF;
  IF p_actor_type IS NULL OR p_actor_type NOT IN ('user', 'api_key', 'app', 'rule', 'loop', 'integration', 'sync', 'import', 'system', 'share_link') THEN
    RAISE EXCEPTION 'app.set_context: unknown actor type' USING ERRCODE = '22023';
  END IF;
  PERFORM set_config('app.workspace_id', coalesce(p_ws::text, ''), true), set_config('app.user_id', coalesce(p_user::text, ''), true),
    set_config('app.member_type', p_member_type, true), set_config('app.actor_type', p_actor_type, true),
    set_config('app.view_as_session_id', coalesce(p_view_as::text, ''), true), set_config('app.is_admin', CASE WHEN p_is_admin THEN '1' ELSE '' END, true);
  -- one statement, one snapshot: both epochs of the same instant; ws_isolation (applies to the definer too) limits the read to the workspace just set
  RETURN QUERY SELECT
    coalesce((SELECT r.roles_epoch FROM public.authz_roles_epochs r WHERE r.workspace_id = p_ws), 0)::bigint,
    coalesce((SELECT s.authz_epoch FROM public.authz_subject_epochs s WHERE s.workspace_id = p_ws AND s.user_id = p_user), 0)::bigint;
END
$f$;
-- the definer owns the function now, so the grant block runs in the same window (the migration role could not run it afterwards)
REVOKE ALL ON FUNCTION app.set_context(uuid, uuid, text, text, uuid, boolean) FROM PUBLIC;
GRANT EXECUTE ON FUNCTION app.set_context(uuid, uuid, text, text, uuid, boolean) TO draqen_app, draqen_worker;
RESET ROLE;
REVOKE CREATE ON SCHEMA app FROM draqen_definer;

SELECT ops.check_roles(true);
