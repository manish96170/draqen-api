//go:build dbtest

package roles

const cursorFn = `CREATE OR REPLACE FUNCTION ops.user_cursor_must_grow() RETURNS trigger LANGUAGE plpgsql SET search_path = pg_catalog AS `

const ownPolicy = `CREATE POLICY user_only ON user_cursors AS RESTRICTIVE FOR ALL TO draqen_app, draqen_worker USING (user_id = nullif(current_setting('app.user_id', true), '')::uuid) WITH CHECK (user_id = nullif(current_setting('app.user_id', true), '')::uuid)`

const syncLeak = `CREATE FUNCTION public.leak_sync() RETURNS trigger LANGUAGE plpgsql SECURITY DEFINER SET search_path = pg_catalog AS $f$ BEGIN
  INSERT INTO public.workspace_sync (workspace_id, last_sync_id) VALUES (NEW.workspace_id, 1) ON CONFLICT (workspace_id) DO UPDATE SET last_sync_id = workspace_sync.last_sync_id + 1; RETURN NEW; END $f$;
  CREATE TRIGGER leak_sync AFTER INSERT OR UPDATE ON user_cursors FOR EACH ROW EXECUTE FUNCTION public.leak_sync()`

var cursorMutations = []settingMutation{
	{"NO FORCE ROW LEVEL SECURITY", `ALTER TABLE user_cursors NO FORCE ROW LEVEL SECURITY`, `ALTER TABLE user_cursors FORCE ROW LEVEL SECURITY`},
	{"DISABLE ROW LEVEL SECURITY", `ALTER TABLE user_cursors DISABLE ROW LEVEL SECURITY`, `ALTER TABLE user_cursors ENABLE ROW LEVEL SECURITY`},
	{"workspace policy USING (true)", `DROP POLICY ws_isolation ON user_cursors; CREATE POLICY ws_isolation ON user_cursors USING (true) WITH CHECK (true)`,
		`DROP POLICY ws_isolation ON user_cursors; CREATE POLICY ws_isolation ON user_cursors USING (workspace_id = nullif(current_setting('app.workspace_id', true), '')::uuid) WITH CHECK (workspace_id = nullif(current_setting('app.workspace_id', true), '')::uuid)`},
	{"drop the per-user policy", `DROP POLICY user_only ON user_cursors`, ownPolicy},
	{"per-user policy USING (true)", `DROP POLICY user_only ON user_cursors; CREATE POLICY user_only ON user_cursors AS RESTRICTIVE FOR ALL TO draqen_app, draqen_worker USING (true) WITH CHECK (true)`, `DROP POLICY user_only ON user_cursors; ` + ownPolicy},
	{"per-user policy without WITH CHECK", `DROP POLICY user_only ON user_cursors; CREATE POLICY user_only ON user_cursors AS RESTRICTIVE FOR ALL TO draqen_app, draqen_worker USING (user_id = nullif(current_setting('app.user_id', true), '')::uuid)`, `DROP POLICY user_only ON user_cursors; ` + ownPolicy},
	{"per-user policy only for SELECT", `DROP POLICY user_only ON user_cursors; CREATE POLICY user_only ON user_cursors AS RESTRICTIVE FOR SELECT TO draqen_app, draqen_worker USING (user_id = nullif(current_setting('app.user_id', true), '')::uuid)`, `DROP POLICY user_only ON user_cursors; ` + ownPolicy},
	{"per-user policy not for the app role", `DROP POLICY user_only ON user_cursors; CREATE POLICY user_only ON user_cursors AS RESTRICTIVE FOR ALL TO draqen_worker USING (user_id = nullif(current_setting('app.user_id', true), '')::uuid) WITH CHECK (user_id = nullif(current_setting('app.user_id', true), '')::uuid)`, `DROP POLICY user_only ON user_cursors; ` + ownPolicy},
	{"per-user policy permissive", `DROP POLICY user_only ON user_cursors; CREATE POLICY user_only ON user_cursors AS PERMISSIVE FOR ALL TO draqen_app, draqen_worker USING (user_id = nullif(current_setting('app.user_id', true), '')::uuid) WITH CHECK (user_id = nullif(current_setting('app.user_id', true), '')::uuid)`, `DROP POLICY user_only ON user_cursors; ` + ownPolicy},
	{"extra permissive SELECT policy", `CREATE POLICY open ON user_cursors FOR SELECT USING (true)`, `DROP POLICY open ON user_cursors`},
	{"app DELETE", `GRANT DELETE ON user_cursors TO draqen_app`, `REVOKE DELETE ON user_cursors FROM draqen_app`},
	{"app TRUNCATE", `GRANT TRUNCATE ON user_cursors TO draqen_app`, `REVOKE TRUNCATE ON user_cursors FROM draqen_app`},
	{"app UPDATE of every column", `GRANT UPDATE ON user_cursors TO draqen_app`, `REVOKE UPDATE ON user_cursors FROM draqen_app; GRANT UPDATE (seq) ON user_cursors TO draqen_app`},
	{"app UPDATE of user_id", `GRANT UPDATE (user_id) ON user_cursors TO draqen_app`, `REVOKE UPDATE (user_id) ON user_cursors FROM draqen_app`},
	{"app UPDATE of id", `GRANT UPDATE (id) ON user_cursors TO draqen_app`, `REVOKE UPDATE (id) ON user_cursors FROM draqen_app`},
	{"app loses INSERT of seq", `REVOKE INSERT (seq) ON user_cursors FROM draqen_app`, `GRANT INSERT (seq) ON user_cursors TO draqen_app`},
	{"app loses UPDATE of seq", `REVOKE UPDATE (seq) ON user_cursors FROM draqen_app`, `GRANT UPDATE (seq) ON user_cursors TO draqen_app`},
	{"app loses SELECT", `REVOKE SELECT ON user_cursors FROM draqen_app`, `GRANT SELECT ON user_cursors TO draqen_app`},
	{"worker SELECT", `GRANT SELECT ON user_cursors TO draqen_worker`, `REVOKE SELECT ON user_cursors FROM draqen_worker`},
	{"system SELECT", `GRANT SELECT ON user_cursors TO draqen_system`, `REVOKE SELECT ON user_cursors FROM draqen_system`},
	{"reporting SELECT", `GRANT SELECT ON user_cursors TO draqen_reporting`, `REVOKE SELECT ON user_cursors FROM draqen_reporting`},
	{"PUBLIC SELECT", `GRANT SELECT ON user_cursors TO PUBLIC`, `REVOKE SELECT ON user_cursors FROM PUBLIC`},
	{"PUBLIC column grant", `GRANT SELECT (seq) ON user_cursors TO PUBLIC`, `REVOKE SELECT (seq) ON user_cursors FROM PUBLIC`},
	{"drop UNIQUE (workspace_id, id)", `ALTER TABLE user_cursors DROP CONSTRAINT user_cursors_workspace_id_id_key`, `ALTER TABLE user_cursors ADD CONSTRAINT user_cursors_workspace_id_id_key UNIQUE (workspace_id, id)`},
	{"drop seq CHECK", `ALTER TABLE user_cursors DROP CONSTRAINT user_cursors_seq_check`, `ALTER TABLE user_cursors ADD CONSTRAINT user_cursors_seq_check CHECK (seq > 0)`},
	{"disable the trigger", `ALTER TABLE user_cursors DISABLE TRIGGER cursor_must_grow`, `ALTER TABLE user_cursors ENABLE TRIGGER cursor_must_grow`},
	{"trigger accepts everything", cursorFn + `$f$ BEGIN RETURN NEW; END $f$`, restoreGuard},
	{"trigger lets a cursor step back", cursorFn + `$f$ BEGIN IF TG_OP = 'INSERT' THEN NEW.seq := 1; ELSIF NEW.seq > OLD.seq + 1 THEN RAISE EXCEPTION 'x' USING ERRCODE = '23514'; END IF; RETURN NEW; END $f$`, restoreGuard},
	{"trigger lets a cursor jump", cursorFn + `$f$ BEGIN IF TG_OP = 'INSERT' THEN NEW.seq := 1; ELSIF NEW.seq < OLD.seq THEN RAISE EXCEPTION 'x' USING ERRCODE = '23514'; END IF; RETURN NEW; END $f$`, restoreGuard},
	{"trigger keeps the written start value", cursorFn + `$f$ BEGIN IF TG_OP = 'UPDATE' AND NEW.seq <> OLD.seq + 1 THEN RAISE EXCEPTION 'x' USING ERRCODE = '23514'; END IF; RETURN NEW; END $f$`, restoreGuard},
	{"trigger keeps the caller's id", cursorFn + `$f$ BEGIN IF TG_OP = 'INSERT' THEN NEW.seq := 1; ELSIF NEW.seq <> OLD.seq AND NEW.seq - 1 <> OLD.seq THEN RAISE EXCEPTION 'x' USING ERRCODE = '23514'; END IF; RETURN NEW; END $f$`, restoreGuard},
	{"trigger overflows at the maximum", cursorFn + `$f$ BEGIN IF TG_OP = 'INSERT' THEN NEW.seq := 1; NEW.id := gen_random_uuid(); ELSIF NEW.seq NOT IN (OLD.seq, OLD.seq + 1) THEN RAISE EXCEPTION 'x' USING ERRCODE = '23514'; END IF; RETURN NEW; END $f$`, restoreGuard},
	{"trigger becomes SECURITY DEFINER", `ALTER FUNCTION ops.user_cursor_must_grow() SECURITY DEFINER`, `ALTER FUNCTION ops.user_cursor_must_grow() SECURITY INVOKER`},
	{"trigger loses search_path", `ALTER FUNCTION ops.user_cursor_must_grow() RESET search_path`, `ALTER FUNCTION ops.user_cursor_must_grow() SET search_path = pg_catalog`},
	{"EXECUTE on the trigger for app", `GRANT EXECUTE ON FUNCTION ops.user_cursor_must_grow() TO draqen_app`, `REVOKE EXECUTE ON FUNCTION ops.user_cursor_must_grow() FROM draqen_app`},
	{"EXECUTE on the trigger for PUBLIC", `GRANT EXECUTE ON FUNCTION ops.user_cursor_must_grow() TO PUBLIC`, `REVOKE EXECUTE ON FUNCTION ops.user_cursor_must_grow() FROM PUBLIC`},
	{"a write allocates a sync_id", syncLeak, `DROP TRIGGER leak_sync ON user_cursors; DROP FUNCTION public.leak_sync()`},
}
