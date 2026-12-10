//go:build dbtest

package roles

import (
	"context"
	"strings"
	"testing"
)

// F10-92: constraints of documents, dashboards, share links, saved views, the KB and the rollups.
func TestPlanningBaseContentRules(t *testing.T) {
	e := setup(t)
	e.planFixture(t)
	ctx := context.Background()
	su := e.conn(t, "postgres", "draqen")
	ws := wsA
	exec := func(q string) error { _, err := su.Exec(ctx, strings.ReplaceAll(q, ":WS:", ws.String())); return err }
	// documents: exactly one scope column, no self parent
	expectRefused(t, "two scopes", exec(`INSERT INTO documents (id, workspace_id, scope_type, sort_key, team_id, project_id) VALUES (gen_random_uuid(), ':WS:', 'team', 'a', md5(':WS:' || 't1')::uuid, md5(':WS:' || 'pb')::uuid)`), "23514")
	expectRefused(t, "one review note per cycle", func() error {
		if err := exec(`INSERT INTO documents (id, workspace_id, scope_type, sort_key, cycle_id) VALUES (gen_random_uuid(), ':WS:', 'cycle', 'a', md5(':WS:' || 'cy1')::uuid)`); err != nil {
			return err
		}
		return exec(`INSERT INTO documents (id, workspace_id, scope_type, sort_key, cycle_id) VALUES (gen_random_uuid(), ':WS:', 'cycle', 'b', md5(':WS:' || 'cy1')::uuid)`)
	}(), "23505")
	// the lock heartbeat does not move updated_at; a title change does
	exec(`UPDATE documents SET updated_at = '2000-01-01' WHERE id = md5(':WS:' || 'doc')::uuid`)
	exec(`UPDATE documents SET last_seq = last_seq + 1, edit_lock_last_beat_at = now() WHERE id = md5(':WS:' || 'doc')::uuid`)
	if n := column(t, e, `SELECT 'x' FROM documents WHERE id = md5($1 || 'doc')::uuid AND updated_at = '2000-01-01'`, ws.String()); len(n) != 1 {
		t.Errorf("a heartbeat moved updated_at")
	}
	exec(`UPDATE documents SET title = 'T' WHERE id = md5(':WS:' || 'doc')::uuid`)
	if n := column(t, e, `SELECT 'x' FROM documents WHERE id = md5($1 || 'doc')::uuid AND updated_at > '2000-01-02'`, ws.String()); len(n) != 1 {
		t.Errorf("a title change did not move updated_at")
	}
	// dashboards: widget_count follows the widgets, the grid is checked
	w := func(x, wd int, tag string) error {
		return exec(`INSERT INTO dashboard_widgets (id, workspace_id, dashboard_id, type, x, y, w, h, config) VALUES (md5(':WS:' || '` + tag + `')::uuid, ':WS:', md5(':WS:' || 'db')::uuid, 'kpi', ` + itoa(x) + `, 0, ` + itoa(wd) + `, 2, '{}')`)
	}
	if err := w(0, 4, "w1"); err != nil {
		t.Fatal(err)
	}
	if err := w(4, 4, "w2"); err != nil {
		t.Fatal(err)
	}
	expectRefused(t, "widget off the grid", w(10, 4, "w3"), "23514")
	if n := column(t, e, `SELECT widget_count::text FROM dashboards WHERE id = md5($1 || 'db')::uuid`, ws.String()); n[0] != "2" {
		t.Errorf("widget_count %v, want 2", n)
	}
	exec(`DELETE FROM dashboard_widgets WHERE id = md5(':WS:' || 'w1')::uuid`)
	if n := column(t, e, `SELECT widget_count::text FROM dashboards WHERE id = md5($1 || 'db')::uuid`, ws.String()); n[0] != "1" {
		t.Errorf("widget_count after delete %v, want 1", n)
	}
	// share links: a roadmap needs no target, anything else does; a document link cannot be restricted to a customer
	slink := func(tt, target, extra string) error {
		return exec(`INSERT INTO share_links (id, workspace_id, target_type, target_id, token_hash, token_prefix, expires_at` + extra + `) VALUES (gen_random_uuid(), ':WS:', '` + tt + `', ` + target + `, gen_random_uuid()::text::bytea, 'abcdef', now() + interval '1 day'` + strings.Repeat("", 0) + `)`)
	}
	if err := slink("roadmap", "NULL", ""); err != nil {
		t.Errorf("roadmap link: %v", err)
	}
	expectRefused(t, "view link without target", slink("view", "NULL", ""), "23514")
	expectRefused(t, "bad purpose", exec(`INSERT INTO share_links (id, workspace_id, target_type, target_id, purpose, token_hash, token_prefix, expires_at) VALUES (gen_random_uuid(), ':WS:', 'view', gen_random_uuid(), 'tv', gen_random_uuid()::text::bytea, 'abcdef', now())`), "23514")
	// saved views: the team scope needs a team
	expectRefused(t, "team view without team", exec(`INSERT INTO saved_views (id, workspace_id, entity_type, scope, owner_id, name, sort_key) VALUES (gen_random_uuid(), ':WS:', 'issue', 'team', md5(':WS:' || 'u3')::uuid, 'v', 'a')`), "23514")
}

// F10-92: constraints of the KB tables and the rollups.
func TestPlanningBaseKBRules(t *testing.T) {
	e := setup(t)
	e.planFixture(t)
	ctx := context.Background()
	su := e.conn(t, "postgres", "draqen")
	ws := wsA
	exec := func(q string) error { _, err := su.Exec(ctx, strings.ReplaceAll(q, ":WS:", ws.String())); return err }
	// KB: public articles need a category; a published article needs a published version
	expectRefused(t, "public article without category", exec(`INSERT INTO kb_translation_groups (id, workspace_id, default_language, kind) VALUES (md5(':WS:' || 'tg')::uuid, ':WS:', 'en', 'article');
	  INSERT INTO kb_articles (id, workspace_id, translation_group_id, language, slug, etag, audience) VALUES (gen_random_uuid(), ':WS:', md5(':WS:' || 'tg')::uuid, 'en', 'a1', 'e', 'public')`), "23514")
	expectRefused(t, "published without version", exec(`INSERT INTO kb_articles (id, workspace_id, translation_group_id, language, slug, etag, status) VALUES (gen_random_uuid(), ':WS:', md5(':WS:' || 'tg')::uuid, 'de', 'a2', 'e', 'published')`), "23514")
	// rollups: the histogram length is checked, the NIL level is refused in the level counts
	expectRefused(t, "level counts with the NIL level", exec(`INSERT INTO daily_issue_level_counts (workspace_id, stat_date, security_level_id, team_id, issue_type_id, priority, status_category) VALUES (':WS:', current_date, '00000000-0000-0000-0000-000000000000', gen_random_uuid(), gen_random_uuid(), 0, 'backlog')`), "23514")
	expectRefused(t, "SLA histogram length", exec(`INSERT INTO sla_stats_daily (workspace_id, stat_date, metric, team_id, policy_id, priority, elapsed_hist) VALUES (':WS:', current_date, 'resolution', gen_random_uuid(), gen_random_uuid(), 0, ARRAY[1,2])`), "23514")
}
