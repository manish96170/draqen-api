//go:build dbtest

package roles

import (
	"strings"

	"github.com/jackc/pgx/v5"
)

const simple = pgx.QueryExecModeSimpleProtocol

type settingMutation struct{ name, brk, fix string }

// restoreGuard asks the harness to put back the definition it read before the mutation
const restoreGuard = "@def"

const guardBody = `$f$ BEGIN RETURN NEW; END $f$`

var settingMutations = []settingMutation{
	{"NO FORCE ROW LEVEL SECURITY", `ALTER TABLE settings NO FORCE ROW LEVEL SECURITY`, `ALTER TABLE settings FORCE ROW LEVEL SECURITY`},
	{"DISABLE ROW LEVEL SECURITY", `ALTER TABLE settings DISABLE ROW LEVEL SECURITY`, `ALTER TABLE settings ENABLE ROW LEVEL SECURITY`},
	{"policy USING (true)", `DROP POLICY ws_isolation ON settings; CREATE POLICY ws_isolation ON settings USING (true) WITH CHECK (true)`,
		`DROP POLICY ws_isolation ON settings; CREATE POLICY ws_isolation ON settings USING (workspace_id = nullif(current_setting('app.workspace_id', true), '')::uuid) WITH CHECK (workspace_id = nullif(current_setting('app.workspace_id', true), '')::uuid)`},
	{"extra permissive SELECT policy", `CREATE POLICY open ON settings FOR SELECT USING (true)`, `DROP POLICY open ON settings`},
	{"system policy plus grant", `GRANT SELECT ON settings TO draqen_system; CREATE POLICY sys ON settings TO draqen_system USING (true)`, `DROP POLICY sys ON settings; REVOKE SELECT ON settings FROM draqen_system`},
	{"app UPDATE of every column", `GRANT UPDATE ON settings TO draqen_app`, `REVOKE UPDATE ON settings FROM draqen_app; GRANT UPDATE (value, is_locked, locked_by_id, version, updated_by_id) ON settings TO draqen_app`},
	{"app UPDATE of scope_id", `GRANT UPDATE (scope_id) ON settings TO draqen_app`, `REVOKE UPDATE (scope_id) ON settings FROM draqen_app`},
	{"app TRUNCATE on settings", `GRANT TRUNCATE ON settings TO draqen_app`, `REVOKE TRUNCATE ON settings FROM draqen_app`},
	{"app write on setting_defs", `GRANT INSERT, UPDATE, DELETE ON setting_defs TO draqen_app`, `REVOKE INSERT, UPDATE, DELETE ON setting_defs FROM draqen_app`},
	{"system SELECT on setting_defs", `GRANT SELECT ON setting_defs TO draqen_system`, `REVOKE SELECT ON setting_defs FROM draqen_system`},
	{"system INSERT on setting_defs", `GRANT INSERT ON setting_defs TO draqen_system`, `REVOKE INSERT ON setting_defs FROM draqen_system`},
	{"system UPDATE of one column", `GRANT UPDATE (category) ON setting_defs TO draqen_system`, `REVOKE UPDATE (category) ON setting_defs FROM draqen_system`},
	{"system privilege on settings", `GRANT SELECT ON settings TO draqen_system`, `REVOKE SELECT ON settings FROM draqen_system`},
	{"worker reads settings", `GRANT SELECT ON settings TO draqen_worker`, `REVOKE SELECT ON settings FROM draqen_worker`},
	{"reporting reads setting_defs", `GRANT SELECT ON setting_defs TO draqen_reporting`, `REVOKE SELECT ON setting_defs FROM draqen_reporting`},
	{"PUBLIC reads setting_defs", `GRANT SELECT ON setting_defs TO PUBLIC`, `REVOKE SELECT ON setting_defs FROM PUBLIC`},
	{"PUBLIC column grant on settings", `GRANT SELECT (value) ON settings TO PUBLIC`, `REVOKE SELECT (value) ON settings FROM PUBLIC`},
	{"app loses SELECT on setting_defs", `REVOKE SELECT ON setting_defs FROM draqen_app`, `GRANT SELECT ON setting_defs TO draqen_app`},
	{"drop UNIQUE (workspace_id, id)", `ALTER TABLE settings DROP CONSTRAINT settings_workspace_id_id_key`, `ALTER TABLE settings ADD CONSTRAINT settings_workspace_id_id_key UNIQUE (workspace_id, id)`},
	{"drop UNIQUE scope key", `ALTER TABLE settings DROP CONSTRAINT settings_workspace_id_scope_type_scope_id_key_key`, `ALTER TABLE settings ADD CONSTRAINT settings_workspace_id_scope_type_scope_id_key_key UNIQUE (workspace_id, scope_type, scope_id, key)`},
	{"drop key reference", `ALTER TABLE settings DROP CONSTRAINT settings_key_fkey`, `ALTER TABLE settings ADD CONSTRAINT settings_key_fkey FOREIGN KEY (key) REFERENCES setting_defs (key)`},
	{"cascade key reference", `ALTER TABLE settings DROP CONSTRAINT settings_key_fkey; ALTER TABLE settings ADD CONSTRAINT settings_key_fkey FOREIGN KEY (key) REFERENCES setting_defs (key) ON DELETE CASCADE`,
		`ALTER TABLE settings DROP CONSTRAINT settings_key_fkey; ALTER TABLE settings ADD CONSTRAINT settings_key_fkey FOREIGN KEY (key) REFERENCES setting_defs (key)`},
	{"drop workspace scope CHECK", `ALTER TABLE settings DROP CONSTRAINT settings_check`, `ALTER TABLE settings ADD CONSTRAINT settings_check CHECK (scope_type <> 'workspace' OR scope_id = workspace_id)`},
	{"drop scope_type CHECK", `ALTER TABLE settings DROP CONSTRAINT settings_scope_type_check`, `ALTER TABLE settings ADD CONSTRAINT settings_scope_type_check CHECK (scope_type IN ('workspace', 'team', 'project', 'role', 'user'))`},
	{"drop version CHECK", `ALTER TABLE settings DROP CONSTRAINT settings_version_check`, `ALTER TABLE settings ADD CONSTRAINT settings_version_check CHECK (version >= 1)`},
	{"drop guard trigger", `ALTER TABLE settings DISABLE TRIGGER settings_guard`, `ALTER TABLE settings ENABLE TRIGGER settings_guard`},
	{"guard accepts everything", `CREATE OR REPLACE FUNCTION settings_guard() RETURNS trigger LANGUAGE plpgsql SET search_path = pg_catalog AS ` + guardBody, restoreGuard},
	{"guard becomes SECURITY DEFINER", `ALTER FUNCTION settings_guard() SECURITY DEFINER`, `ALTER FUNCTION settings_guard() SECURITY INVOKER`},
	{"guard loses search_path", `ALTER FUNCTION settings_guard() RESET search_path`, `ALTER FUNCTION settings_guard() SET search_path = pg_catalog`},
	{"EXECUTE on guard for app", `GRANT EXECUTE ON FUNCTION settings_guard() TO draqen_app`, `REVOKE EXECUTE ON FUNCTION settings_guard() FROM draqen_app`},
	{"EXECUTE on guard for PUBLIC", `GRANT EXECUTE ON FUNCTION settings_guard() TO PUBLIC`, `REVOKE EXECUTE ON FUNCTION settings_guard() FROM PUBLIC`},
	guardScopes("team"), guardScopes("project"), guardScopes("role"), guardScopes("user"),
	{"setting_defs gains workspace_id", `ALTER TABLE setting_defs ADD COLUMN workspace_id uuid`, `ALTER TABLE setting_defs DROP COLUMN workspace_id`},
	{"drop scope index", `DROP INDEX ix_settings_scope`, `CREATE INDEX ix_settings_scope ON settings (workspace_id, scope_type, scope_id)`},
	{"drop key index", `DROP INDEX ix_settings_key`, `CREATE INDEX ix_settings_key ON settings (workspace_id, key)`},
}

// guardScopes relaxes the refusal of non-workspace scopes to also admit one scope type; the checks must notice (U96-R2-02)
func guardScopes(scope string) settingMutation {
	repl := strings.ReplaceAll("NOT IN ('workspace', '"+scope+"')", "'", "''")
	return settingMutation{"guard admits " + scope + " scope", `DO $m$ BEGIN EXECUTE replace(pg_get_functiondef('settings_guard()'::regprocedure), '<> ''workspace''', '` + repl + `'); END $m$`, restoreGuard}
}
