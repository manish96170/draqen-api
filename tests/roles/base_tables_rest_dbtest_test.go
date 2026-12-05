//go:build dbtest

package roles

import "testing"

// F00-U112: provider, settings, cache, usage, sink and verification constraints.
func TestBaseTablesAppConstraintsRest(t *testing.T) {
	e := setup(t)
	runSeq(t, e, wsA, []cfgTry{
		{"provider", `INSERT INTO translation_providers (id, workspace_id, provider, name) VALUES (` + idExpr + `, $1, 'deepl', 'Main')`, []any{wsA}, 1, ""},
		{"provider name differs only by case", `INSERT INTO translation_providers (id, workspace_id, provider, name) VALUES (` + idExpr + `, $1, 'deepl', 'MAIN')`, []any{wsA}, 0, "23505"},
		{"unknown provider", `INSERT INTO translation_providers (id, workspace_id, provider, name) VALUES (` + idExpr + `, $1, 'bogus', 'x')`, []any{wsA}, 0, "23514"},
		{"unknown provider status", `INSERT INTO translation_providers (id, workspace_id, provider, name, status) VALUES (` + idExpr + `, $1, 'google', 'x', 'bogus')`, []any{wsA}, 0, "23514"},
		{"settings", `INSERT INTO translation_settings (workspace_id) VALUES ($1)`, []any{wsA}, 1, ""},
		{"second settings row", `INSERT INTO translation_settings (workspace_id) VALUES ($1)`, []any{wsA}, 0, "23505"},
		{"settings of another workspace", `INSERT INTO translation_settings (workspace_id) VALUES ($1)`, []any{wsB}, 0, "42501"},
		{"settings idle days zero", `UPDATE translation_settings SET cache_idle_days = 0`, nil, 0, "23514"},
		{"settings delete", `DELETE FROM translation_settings`, nil, 0, "42501"},
		{"cache row", `INSERT INTO translation_cache (workspace_id, key, source_lang, target_lang, provider, translated_text, chars) VALUES ($1, '\x01', 'en', 'de', 'deepl', 'x', 1)`, []any{wsA}, 1, ""},
		{"repeated cache key", `INSERT INTO translation_cache (workspace_id, key, source_lang, target_lang, provider, translated_text, chars) VALUES ($1, '\x01', 'en', 'de', 'deepl', 'x', 1)`, []any{wsA}, 0, "23505"},
		{"cache segment kind", `INSERT INTO translation_cache (workspace_id, key, source_lang, target_lang, provider, translated_text, chars, segment_kind) VALUES ($1, '\x02', 'en', 'de', 'deepl', 'x', 1, 'bogus')`, []any{wsA}, 0, "23514"},
		{"cache hit", `UPDATE translation_cache SET hits = hits + 1, last_hit_at = now()`, nil, 1, ""},
		{"cache key update", `UPDATE translation_cache SET key = '\x03'`, nil, 0, "42501"},
		{"usage row", `INSERT INTO translation_usage (workspace_id, month, provider, chars_translated, requests, cache_hits, cache_hit_chars, failures) VALUES ($1, '2026-12-01', 'deepl', 1, 1, 0, 0, 0)`, []any{wsA}, 1, ""},
		{"repeated usage month", `INSERT INTO translation_usage (workspace_id, month, provider, chars_translated, requests, cache_hits, cache_hit_chars, failures) VALUES ($1, '2026-12-01', 'deepl', 1, 1, 0, 0, 0)`, []any{wsA}, 0, "23505"},
		{"negative usage", `UPDATE translation_usage SET failures = -1`, nil, 0, "23514"},
		{"sink", insSink, []any{wsA, "s3", "log", "drop"}, 1, ""},
		{"unknown sink kind", insSink, []any{wsA, "bogus", "log", "drop"}, 0, "23514"},
		{"unknown sink level", insSink, []any{wsA, "s3", "bogus", "drop"}, 0, "23514"},
		{"unknown sink restricted filter", insSink, []any{wsA, "s3", "log", "bogus"}, 0, "23514"},
		{"sink of another workspace", insSink, []any{wsB, "s3", "log", "drop"}, 0, "42501"},
		{"sink workspace update", `UPDATE audit_sinks SET workspace_id = $1`, []any{wsB}, 0, "42501"},
		{"verification", insVerify, []any{wsA, 1, 5, "running"}, 1, ""},
		{"verification range reversed", insVerify, []any{wsA, 5, 1, "running"}, 0, "23514"},
		{"verification whole chain", insVerify, []any{wsA, nil, nil, "ok"}, 1, ""},
		{"unknown verification status", insVerify, []any{wsA, nil, nil, "bogus"}, 0, "23514"},
	})
}
