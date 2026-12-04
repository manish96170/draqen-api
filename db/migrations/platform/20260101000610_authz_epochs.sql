-- +module: platform
-- +phase: expand
-- Owner: F00 (U66, DEC-2). Segmented authorization epochs: roles_epoch (shared by many subjects) and authz_epoch (one per member). app.set_context
-- returns the pair of the context workspace and user in the same round trip. The identity tables (workspaces, workspace_members) do not exist yet, so
-- the epochs live in one platform table written only by internal/platform/authzepoch (the bump statements, lock-order step 7): the row with the nil
-- subject_id is the workspace row (roles_epoch), every other row belongs to one member (authz_epoch); the nil uuid sorts first, so the workspace row
-- is also the first lock of an ascending batch. A missing row reads as 0, the documented "not loaded" value of reqctx.Epochs that no cache stores or
-- serves under. Epochs never decrease or jump (trigger) and rows are never deleted by a runtime role. The nil subject is the workspace row, never a member: a nil or NULL user has no member epoch (0).
-- app.set_context is owned by draqen_definer after 20260101000500, so the migration role can neither redefine nor re-grant it. The body is replaced
-- through SET LOCAL ROLE draqen_definer (which the migration role holds SET-only); CREATE on schema app is lent for that statement and taken back.
-- CREATE OR REPLACE keeps the owner; the grant block is repeated in the same window (draqen_app and draqen_worker, nothing for PUBLIC).
-- +goose Up
CREATE TABLE authz_epochs (
  workspace_id uuid NOT NULL,
  subject_id uuid NOT NULL,
  id uuid NOT NULL DEFAULT gen_random_uuid(),
  authz_epoch bigint NOT NULL DEFAULT 1 CHECK (authz_epoch > 0),
  bumped_mark text NOT NULL DEFAULT '',
  PRIMARY KEY (workspace_id, subject_id),
  UNIQUE (workspace_id, id)
) WITH (fillfactor = 50, autovacuum_vacuum_scale_factor = 0, autovacuum_vacuum_threshold = 200);

ALTER TABLE authz_epochs ENABLE ROW LEVEL SECURITY;
ALTER TABLE authz_epochs FORCE ROW LEVEL SECURITY;
CREATE POLICY ws_isolation ON authz_epochs USING (workspace_id = nullif(current_setting('app.workspace_id', true), '')::uuid) WITH CHECK (workspace_id = nullif(current_setting('app.workspace_id', true), '')::uuid);

-- The context GUC is forgeable (data-model 01 3.0.1), so a session that sets it can reach the rows of another workspace through ws_isolation, here as on every
-- tenant table. What it can do with them is therefore narrowed to what a bump does: a new row always starts at 1 (the written value is ignored), an update keeps
-- the value or adds exactly 1. An epoch cannot go back (a cache could then serve a revoked allow), cannot jump, and cannot be pushed to the bigint limit (a
-- victim's bumps would fail for good). A row is never deleted by a runtime role. A forged session can still raise a victim's epoch by one per statement, which
-- only empties caches; closing that needs an authenticated workspace binding (proposal awaiting owner).
-- bumped_mark says which top-level transaction last raised the row. It lives in the row, so a rollback to a savepoint undoes it with the update: authzepoch
-- raises a row once per transaction (it leaves out the rows marked with the current transaction) and checks the lock order against the rows this transaction
-- raised, from the database and not from state of the caller. The mark is the start time of this server process plus the 64-bit transaction id: a mark
-- carried into another cluster or another server run by a dump, a restore or a replica can never equal a mark of the current run, which a bare transaction
-- id could (ids restart in every cluster). Only the trigger writes it.
CREATE FUNCTION ops.authz_txmark() RETURNS text LANGUAGE sql STABLE SET search_path = pg_catalog AS $f$
  SELECT extract(epoch FROM pg_postmaster_start_time())::text || ':' || pg_current_xact_id()::text
$f$;
REVOKE ALL ON FUNCTION ops.authz_txmark() FROM PUBLIC;
GRANT EXECUTE ON FUNCTION ops.authz_txmark() TO draqen_app;
CREATE FUNCTION ops.authz_epoch_must_grow() RETURNS trigger LANGUAGE plpgsql SET search_path = pg_catalog AS $f$
BEGIN
  IF TG_OP = 'INSERT' THEN
    NEW.authz_epoch := 1;
    NEW.bumped_mark := ops.authz_txmark();
  ELSIF NEW.authz_epoch NOT IN (OLD.authz_epoch, OLD.authz_epoch + 1) THEN
    RAISE EXCEPTION 'authorization epochs stay or grow by exactly one' USING ERRCODE = '23514';
  ELSIF NEW.authz_epoch = OLD.authz_epoch THEN
    NEW.bumped_mark := OLD.bumped_mark;
  ELSE
    NEW.bumped_mark := ops.authz_txmark();
  END IF;
  RETURN NEW;
END
$f$;
REVOKE ALL ON FUNCTION ops.authz_epoch_must_grow() FROM PUBLIC;
CREATE TRIGGER epoch_must_grow BEFORE INSERT OR UPDATE ON authz_epochs FOR EACH ROW EXECUTE FUNCTION ops.authz_epoch_must_grow();

REVOKE ALL ON authz_epochs FROM PUBLIC;
GRANT SELECT, INSERT (workspace_id, subject_id, id, authz_epoch, bumped_mark), UPDATE (authz_epoch) ON authz_epochs TO draqen_app;
GRANT SELECT ON authz_epochs TO draqen_definer;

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
    coalesce((SELECT r.authz_epoch FROM public.authz_epochs r WHERE r.workspace_id = p_ws AND r.subject_id = '00000000-0000-0000-0000-000000000000'::uuid), 0)::bigint,
    coalesce((SELECT s.authz_epoch FROM public.authz_epochs s WHERE s.workspace_id = p_ws AND s.subject_id = p_user
      AND p_user <> '00000000-0000-0000-0000-000000000000'::uuid), 0)::bigint;
END
$f$;
-- the definer owns the function now, so the grant block runs in the same window (the migration role could not run it afterwards)
REVOKE ALL ON FUNCTION app.set_context(uuid, uuid, text, text, uuid, boolean) FROM PUBLIC;
GRANT EXECUTE ON FUNCTION app.set_context(uuid, uuid, text, text, uuid, boolean) TO draqen_app, draqen_worker;
RESET ROLE;
REVOKE CREATE ON SCHEMA app FROM draqen_definer;

SELECT ops.check_roles(true);
