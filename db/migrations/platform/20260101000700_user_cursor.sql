-- +module: platform
-- +phase: expand
-- Owner: F00 (U65, DEC-2). The per-user cursor of user-private state (data-model 02 3.1): read, unread and snooze changes bump one row of the member and
-- never allocate a sync_id, so they take no part in the workspace_sync lock (the last step of the global lock order). One row per (workspace, user); a
-- missing row reads as 0. internal/platform/usercursor is the only writer: one INSERT ... ON CONFLICT statement on the member's own row.
-- Two policies: ws_isolation (DEC-1 form, permissive) and user_only (restrictive, the row's user must be the context user, app.user_id). The context GUCs are
-- forgeable (data-model 01 3.0.1), so user_only is a bug guard like ws_isolation, not authentication; what a forged session can do with the rows is narrowed
-- to what a bump does: a new row starts at 1 (the written value is ignored), an update keeps the value or adds exactly 1 (no step back, no jump; a keep is what the generic suite's control update does), nobody deletes,
-- the key columns never change, and the id is always chosen by the database (a caller-chosen id would let a unique-index conflict reveal the id of another user's row). The cursor carries no payload and no entity id: it is not a second sync channel.
-- INSERT names every column, as for authz_epochs: the trigger fixes the start value, so naming seq grants no choice, and the generic security suite inserts
-- every column of a table. Grants: the exact list is the grant block at the end of this file (and the PR table); nothing is granted to PUBLIC, draqen_worker, draqen_system or any
-- other role. Not decided here (proposal awaiting owner): worker jobs that change a member's private state (snooze wake-up) and the workspace purge need
-- their own definer function or a grant, added with the unit that owns that job.
-- +goose Up
CREATE TABLE user_cursors (
  workspace_id uuid NOT NULL,
  user_id uuid NOT NULL,
  id uuid NOT NULL DEFAULT gen_random_uuid(),
  seq bigint NOT NULL DEFAULT 1 CHECK (seq > 0),
  PRIMARY KEY (workspace_id, user_id),
  UNIQUE (workspace_id, id),
  CHECK (user_id <> '00000000-0000-0000-0000-000000000000'::uuid)
) WITH (fillfactor = 50, autovacuum_vacuum_scale_factor = 0, autovacuum_vacuum_threshold = 200);

ALTER TABLE user_cursors ENABLE ROW LEVEL SECURITY;
ALTER TABLE user_cursors FORCE ROW LEVEL SECURITY;
CREATE POLICY ws_isolation ON user_cursors USING (workspace_id = nullif(current_setting('app.workspace_id', true), '')::uuid) WITH CHECK (workspace_id = nullif(current_setting('app.workspace_id', true), '')::uuid);
CREATE POLICY user_only ON user_cursors AS RESTRICTIVE FOR ALL TO draqen_app, draqen_worker USING (user_id = nullif(current_setting('app.user_id', true), '')::uuid) WITH CHECK (user_id = nullif(current_setting('app.user_id', true), '')::uuid);

CREATE FUNCTION ops.user_cursor_must_grow() RETURNS trigger LANGUAGE plpgsql SET search_path = pg_catalog AS $f$
BEGIN
  IF TG_OP = 'INSERT' THEN
    NEW.seq := 1;
    NEW.id := gen_random_uuid();
  ELSIF NEW.seq <> OLD.seq AND NEW.seq - 1 <> OLD.seq THEN
    RAISE EXCEPTION 'a user cursor stays or grows by exactly one' USING ERRCODE = '23514';
  END IF;
  RETURN NEW;
END
$f$;
REVOKE ALL ON FUNCTION ops.user_cursor_must_grow() FROM PUBLIC;
CREATE TRIGGER cursor_must_grow BEFORE INSERT OR UPDATE ON user_cursors FOR EACH ROW EXECUTE FUNCTION ops.user_cursor_must_grow();

REVOKE ALL ON user_cursors FROM PUBLIC;
GRANT SELECT, INSERT (workspace_id, user_id, id, seq), UPDATE (seq) ON user_cursors TO draqen_app;

SELECT ops.check_roles(true);
