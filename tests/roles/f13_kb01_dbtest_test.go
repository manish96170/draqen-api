//go:build dbtest

package roles

import (
	"testing"
)

// F13-KB-01 (R-2, R-3, R-4, R-7, R-9, R-10): kb_slug_redirects and the UNLOGGED kb_event_buffer, the view kb_public_redirects and the wrapper kb_public_redirect, and the three indexes.
func TestF13KB01Shape(t *testing.T) {
	e := setup(t)
	e.planFixture(t)
	for _, tb := range []string{"kb_slug_redirects", "kb_event_buffer"} {
		if got := column(t, e, `SELECT relrowsecurity::text || relforcerowsecurity::text FROM pg_class WHERE oid = $1::regclass`, tb); got[0] != "truetrue" {
			t.Errorf("%s row level security %s", tb, got[0])
		}
		if n := column(t, e, `SELECT 'x' FROM pg_policy WHERE polrelid = $1::regclass AND polname = 'ws_isolation' AND polpermissive AND polcmd = '*' AND polroles = '{0}'`, tb); len(n) != 1 {
			t.Errorf("%s: ws_isolation is missing", tb)
		}
	}
	if n := column(t, e, `SELECT 'x' FROM pg_class WHERE oid = 'kb_event_buffer'::regclass AND relpersistence = 'u'`); len(n) != 1 {
		t.Errorf("kb_event_buffer is not UNLOGGED")
	}
	if n := column(t, e, `SELECT 'x' FROM pg_class WHERE oid = 'kb_slug_redirects'::regclass AND relpersistence = 'p'`); len(n) != 1 {
		t.Errorf("kb_slug_redirects is not logged")
	}
	if n := column(t, e, `SELECT 'x' FROM pg_constraint WHERE conrelid = 'kb_slug_redirects'::regclass AND contype = 'p' AND pg_get_constraintdef(oid) = 'PRIMARY KEY (workspace_id, language, old_path)'`); len(n) != 1 {
		t.Errorf("kb_slug_redirects primary key")
	}
	for _, ix := range []string{"ix_kb_event_buffer_created|(created_at)", "ux_kb_categories_path|UNIQUE INDEX", "ix_kb_articles_title_lower_trgm|gin_trgm_ops", "ix_kb_articles_scheduled_any|WHERE ((scheduled_publish_at IS NOT NULL) AND (deleted_at IS NULL))"} {
		name, frag := ix[:indexOf(ix, '|')], ix[indexOf(ix, '|')+1:]
		if n := column(t, e, `SELECT 'x' FROM pg_indexes WHERE indexname = $1 AND indexdef LIKE '%' || $2 || '%'`, name, frag); len(n) != 1 {
			t.Errorf("index %s (%s) missing or different", name, frag)
		}
	}
	if n := column(t, e, `SELECT 'x' FROM pg_proc p WHERE p.proname = 'kb_public_redirect' AND NOT p.prosecdef AND p.proconfig = ARRAY['search_path=pg_catalog, pg_temp']`); len(n) != 1 {
		t.Errorf("kb_public_redirect is not SECURITY INVOKER with the closed search path")
	}
	for _, f := range []string{"kb_public_record_event", "kb_public_record_feedback"} {
		if n := column(t, e, `SELECT 'x' FROM pg_proc WHERE proname = $1`, f); len(n) != 0 {
			t.Errorf("%s exists: it is blocked on auth.kb_record_*", f)
		}
	}
	for _, r := range []string{"draqen_public", "draqen_worker", "draqen_system", "draqen_authn", "draqen_reporting", "draqen_definer"} {
		for _, tb := range []string{"kb_slug_redirects", "kb_event_buffer"} {
			if n := column(t, e, `SELECT 'x' WHERE has_table_privilege($1, $2, 'SELECT,INSERT,UPDATE,DELETE') OR has_table_privilege($1, $2, 'SELECT')`, r, tb); len(n) != 0 {
				t.Errorf("%s holds a privilege on %s", r, tb)
			}
		}
	}
	if n := column(t, e, `SELECT 'x' WHERE has_table_privilege('draqen_public', 'kb_public_redirects', 'SELECT') AND has_function_privilege('draqen_public', 'kb_public_redirect(uuid,text,text)', 'EXECUTE') AND NOT has_function_privilege('draqen_app', 'kb_public_redirect(uuid,text,text)', 'EXECUTE')`); len(n) != 1 {
		t.Errorf("grants of the public redirect path")
	}
}

func indexOf(s string, c byte) int {
	for i := 0; i < len(s); i++ {
		if s[i] == c {
			return i
		}
	}
	return -1
}

func init() {
	for _, tb := range []string{"kb_slug_redirects", "kb_event_buffer"} {
		for _, r := range []string{"draqen_app", "draqen_worker", "draqen_system", "draqen_authn", "draqen_public", "draqen_reporting", "draqen_rollup", "draqen_instance", "draqen_definer"} {
			for _, priv := range []string{"SELECT", "INSERT", "UPDATE", "DELETE"} {
				allowed := (tb == "kb_slug_redirects" && r == "draqen_app") || (tb == "kb_event_buffer" && r == "draqen_rollup" && (priv == "SELECT" || priv == "DELETE"))
				matrix = append(matrix, want{role: r, rel: tb, priv: priv, allowed: allowed})
			}
		}
	}
	for _, r := range []string{"draqen_app", "draqen_worker", "draqen_system", "draqen_authn", "draqen_public", "draqen_reporting", "draqen_rollup", "draqen_instance", "draqen_definer"} {
		matrix = append(matrix, want{role: r, rel: "kb_public_redirects", priv: "SELECT", allowed: r == "draqen_public"}, want{role: r, rel: "kb_public_redirects", priv: "INSERT"})
	}
}
