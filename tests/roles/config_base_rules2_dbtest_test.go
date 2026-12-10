//go:build dbtest

package roles

import "testing"

// F03-37: terminology, regional, languages, domains, branding, blueprints and preferences (3.19 to 3.28, 3.34, 3.35) and the languages seed (P7).
func TestConfigSettingsTablesRules(t *testing.T) {
	e := setup(t)
	e.configFixtureRows(t)
	su := e.conn(t, "postgres", "draqen")
	w := "'" + wsA.String() + "'"
	runIdTries(t, su, []idTry{
		{"term key", `INSERT INTO terminology (workspace_id, term_key, language, singular, plural) VALUES (` + w + `, 'bug', 'en', 'a', 'b')`, "23514"},
		{"term longer than 60", `INSERT INTO terminology (workspace_id, term_key, language, singular, plural) VALUES (` + w + `, 'team', 'en', repeat('a', 61), 'b')`, "23514"},
		{"term of an unknown language", `INSERT INTO terminology (workspace_id, term_key, language, singular, plural) VALUES (` + w + `, 'team', 'xx', 'a', 'b')`, "23503"},
		{"term twice", `INSERT INTO terminology (workspace_id, term_key, language, singular, plural) VALUES (` + w + `, 'issue', 'en', 'a', 'b')`, "23505"},
		{"unknown timezone", `UPDATE workspace_regional SET timezone = 'Mars/Base' WHERE workspace_id = ` + w, "23514"},
		{"known timezone", `UPDATE workspace_regional SET timezone = 'Europe/Berlin' WHERE workspace_id = ` + w, ""},
		{"first weekday", `UPDATE workspace_regional SET first_weekday = 7 WHERE workspace_id = ` + w, "23514"},
		{"working days", `UPDATE workspace_regional SET working_days = '{1,9}' WHERE workspace_id = ` + w, "23514"},
		{"formats date", `UPDATE workspace_regional SET formats = '{"date": "x"}' WHERE workspace_id = ` + w, "23514"},
		{"default language not enabled for the workspace", `UPDATE workspace_regional SET default_language = 'fr'; SET CONSTRAINTS ALL IMMEDIATE`, "23514"},
		{"default language disabled", `UPDATE workspace_languages SET is_enabled = false WHERE workspace_id = ` + w + ` AND language_code = 'en'; SET CONSTRAINTS ALL IMMEDIATE`, "23514"},
		{"default language removed", `DELETE FROM workspace_languages WHERE workspace_id = ` + w + ` AND language_code = 'en'; SET CONSTRAINTS ALL IMMEDIATE`, "23514"},
		{"another language disabled", `UPDATE workspace_languages SET is_enabled = false WHERE workspace_id = ` + w + ` AND language_code = 'es'; SET CONSTRAINTS ALL IMMEDIATE`, ""},
		{"regional row before the language row in one transaction", `INSERT INTO workspaces (id, slug, name, security_policy) VALUES ('00000000-0000-0000-0000-0000000000d1', 'late-lang', 'l', '{}'); INSERT INTO workspace_regional (workspace_id) VALUES ('00000000-0000-0000-0000-0000000000d1'); INSERT INTO workspace_languages (workspace_id, language_code, sort_key) VALUES ('00000000-0000-0000-0000-0000000000d1', 'en', 'a')`, ""},
	})
}

// F03-37: custom domains, branding and blueprints (3.20 to 3.25).
func TestConfigDomainBrandingBlueprintRules(t *testing.T) {
	e := setup(t)
	e.configFixtureRows(t)
	su := e.conn(t, "postgres", "draqen")
	w := "'" + wsA.String() + "'"
	dom := func(host, extra, vals string) string {
		return `INSERT INTO custom_domains (id, workspace_id, hostname, verification_token` + extra + `) VALUES (gen_random_uuid(), ` + w + `, '` + host + `', 't'` + vals + `)`
	}
	bp := func(ws, key, src, extra, vals string) string {
		return `INSERT INTO blueprints (id, workspace_id, key, name_i18n, source` + extra + `) VALUES (gen_random_uuid(), ` + ws + `, '` + key + `', '{}', '` + src + `'` + vals + `)`
	}
	runIdTries(t, su, []idTry{
		{"hostname with an upper case letter", dom("Up.example.test", "", ""), "23514"},
		{"hostname without a dot", dom("localhost", "", ""), "23514"},
		{"hostname with an underscore", dom("a_b.example.test", "", ""), "23514"},
		{"hostname", dom("good.example.test", "", ""), ""},
		{"hostname of another workspace is taken (global unique)", `INSERT INTO custom_domains (id, workspace_id, hostname, verification_token) VALUES (gen_random_uuid(), '` + wsB.String() + `', 'good.example.test', 't')`, "23505"},
		{"hostname twice, case blind", dom("good.example.test", "", ""), "23505"},
		{"domain status", dom("s.example.test", ", status", ", 'bogus'"), "23514"},
		{"domain purpose", dom("p.example.test", ", purpose", ", 'x'"), "23514"},
		{"second instance branding row", `INSERT INTO branding (id, scope) VALUES (gen_random_uuid(), 'instance')`, "23505"},
		{"instance scope with a workspace", `INSERT INTO branding (id, scope, workspace_id) VALUES (gen_random_uuid(), 'instance', ` + w + `)`, "23514"},
		{"workspace scope without a workspace", `INSERT INTO branding (id, scope) VALUES (gen_random_uuid(), 'workspace')`, "23514"},
		{"second branding row of a workspace", `INSERT INTO branding (id, scope, workspace_id) VALUES (gen_random_uuid(), 'workspace', ` + w + `)`, "23505"},
		{"accent colour", `UPDATE branding SET accent_color = 'blue' WHERE workspace_id = ` + w, "23514"},
		{"blueprint source", bp(w, "x", "other", "", ""), "23514"},
		{"builtin flag follows the source", bp(w, "x", "custom", ", is_builtin", ", true"), "23514"},
		{"instance blueprint", bp("NULL", "software-team", "builtin", ", is_builtin", ", true"), ""},
		{"instance blueprint key twice (nulls not distinct)", bp("NULL", "software-team", "builtin", ", is_builtin", ", true"), "23505"},
		{"the same key in a workspace", bp(w, "software-team", "custom", "", ""), ""},
		{"blueprint version twice", `INSERT INTO blueprint_versions (id, workspace_id, blueprint_id, version, format_version, content, parts, checksum) VALUES (gen_random_uuid(), ` + w + `, ` + cq("bp1") + `, 1, 1, '{}', '{}', 'x')`, "23505"},
		{"blueprint version of another workspace's blueprint", `INSERT INTO blueprint_versions (id, workspace_id, blueprint_id, version, format_version, content, parts, checksum) VALUES (gen_random_uuid(), '` + wsB.String() + `', ` + cq("bp1") + `, 2, 1, '{}', '{}', 'x')`, "23503"},
		{"blueprint version with an unknown signing key", `INSERT INTO blueprint_versions (id, workspace_id, blueprint_id, version, format_version, content, parts, checksum, signing_key_id) VALUES (gen_random_uuid(), ` + w + `, ` + cq("bp1") + `, 3, 1, '{}', '{}', 'x', 'nokey')`, "23503"},
		{"application mode", `UPDATE workspace_blueprint_applications SET mode = 'x'`, "23514"},
		{"application status", `UPDATE workspace_blueprint_applications SET status = 'x'`, "23514"},
	})
}

// F03-37: preferences, overrides and the languages seed (3.27, 3.34, 3.35, P7).
func TestConfigPrefsAndLanguageRules(t *testing.T) {
	e := setup(t)
	e.configFixtureRows(t)
	su := e.conn(t, "postgres", "draqen")
	w := "'" + wsA.String() + "'"
	runIdTries(t, su, []idTry{
		{"theme", `UPDATE user_prefs SET theme = 'custom' WHERE workspace_id = ` + w, "23514"},
		{"default home that needs a reference", `UPDATE user_prefs SET default_home = 'team' WHERE workspace_id = ` + w, "23514"},
		{"reference without a default home", `UPDATE user_prefs SET default_home_ref_id = gen_random_uuid() WHERE workspace_id = ` + w, "23514"},
		{"default home with its reference", `UPDATE user_prefs SET default_home = 'team', default_home_ref_id = gen_random_uuid() WHERE workspace_id = ` + w, ""},
		{"preferences of a non member", `INSERT INTO user_prefs (workspace_id, user_id) VALUES (` + w + `, gen_random_uuid())`, "23503"},
		{"ui language", `UPDATE user_prefs SET ui_language = 'xx' WHERE workspace_id = ` + w, "23503"},
		{"override longer than 500", `INSERT INTO ui_string_overrides (workspace_id, key, language, value) VALUES (` + w + `, 'k', 'en', repeat('a', 501))`, "23514"},
	})
	for _, c := range []struct{ name, sql, want string }{
		{"eight seed languages", `SELECT string_agg(code || ':' || coalesce(fallback_code, ''), ',' ORDER BY sort_key) FROM languages`, "en:,en-AU:en,en-GB:en,en-US:en,es:,es-MX:es,fr:,fr-CA:fr"},
	} {
		if got := column(t, e, c.sql); len(got) != 1 || got[0] != c.want {
			t.Errorf("%s: %v", c.name, got)
		}
	}
	runIdTries(t, su, []idTry{
		{"fallback cycle", `UPDATE languages SET fallback_code = 'en-AU' WHERE code = 'en'`, "23514"},
		{"fallback chain of three", `INSERT INTO languages (code, name_en, name_native, fallback_code, catalog_version, sort_key) VALUES ('en-AU-x', 'a', 'a', 'en-AU', '1', 'z'), ('en-AU-y', 'a', 'a', 'en-AU-x', '1', 'z')`, "23514"},
		{"fallback chain of two", `INSERT INTO languages (code, name_en, name_native, fallback_code, catalog_version, sort_key) VALUES ('pt', 'a', 'a', 'en', '1', 'z'), ('pt-BR', 'a', 'a', 'pt', '1', 'z')`, ""},
	})
}

// At most 200 non-archived custom fields per workspace (3.9); an archived one does not count and restoring over the limit is refused.
func TestConfigCustomFieldLimit(t *testing.T) {
	e := setup(t)
	e.configFixtureRows(t)
	su := e.conn(t, "postgres", "draqen")
	w := "'" + wsA.String() + "'"
	runIdTries(t, su, []idTry{
		{"199 more fields", `INSERT INTO custom_field_defs (id, workspace_id, key, type, name_i18n, sort_key) SELECT gen_random_uuid(), ` + w + `, 'f' || g, 'text', '{}', 'a' FROM generate_series(1, 199) g`, ""},
		{"the 201st field", `INSERT INTO custom_field_defs (id, workspace_id, key, type, name_i18n, sort_key) VALUES (gen_random_uuid(), ` + w + `, 'f201', 'text', '{}', 'a')`, "23514"},
		{"an archived field over the limit", `INSERT INTO custom_field_defs (id, workspace_id, key, type, name_i18n, sort_key, archived_at) VALUES (gen_random_uuid(), ` + w + `, 'f202', 'text', '{}', 'a', now())`, ""},
		{"restoring it is refused", `UPDATE custom_field_defs SET archived_at = NULL WHERE key = 'f202'`, "23514"},
		{"another workspace has its own count", `INSERT INTO custom_field_defs (id, workspace_id, key, type, name_i18n, sort_key) VALUES (gen_random_uuid(), '` + wsB.String() + `', 'f201', 'text', '{}', 'a')`, ""},
	})
}
