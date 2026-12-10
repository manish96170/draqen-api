//go:build dbtest

package roles

import (
	"context"
	"strings"
	"testing"
)

// F10-92 follow-up (kb/20261210120400): draqen_app cannot DELETE history rows, the KB stats are written by draqen_rollup only, the parent cascade still purges history,
// RLS is unchanged and kb_public_search keeps working with its closed search path.
func TestPlanningFollowupGrants(t *testing.T) {
	e := setup(t)
	e.planFixture(t)
	ctx := context.Background()
	su := e.conn(t, "postgres", "draqen")
	suLit(t, su, `INSERT INTO kb_translation_groups (id, workspace_id, default_language, kind) VALUES (md5($1 || 'fkg')::uuid, $1, 'en', 'article');
	  INSERT INTO kb_articles (id, workspace_id, translation_group_id, language, slug, etag, audience, status, title, body_text) VALUES (md5($1 || 'fka')::uuid, $1, md5($1 || 'fkg')::uuid, 'en', 'fu', 'e', 'internal', 'draft', 'Follow up', 'x');
	  INSERT INTO doc_snapshots (workspace_id, document_id, seq, state, state_vector) VALUES ($1, md5($1 || 'doc')::uuid, 1, '\x00'::bytea, '\x00'::bytea);
	  INSERT INTO cycle_snapshots (workspace_id, cycle_id, snapshot_date) VALUES ($1, md5($1 || 'cy1')::uuid, current_date);
	  INSERT INTO project_snapshots (workspace_id, project_id, snapshot_date) VALUES ($1, md5($1 || 'pa')::uuid, current_date);
	  INSERT INTO document_versions (id, workspace_id, document_id, version_no, content_json, content_text, ydoc_seq, reason) VALUES (md5($1 || 'fdv')::uuid, $1, md5($1 || 'doc')::uuid, 1, '{}', 't', 0, 'auto')`, wsA)

	for _, tb := range []string{"cycle_snapshots", "project_snapshots", "saved_view_versions", "document_versions", "doc_snapshots", "kb_article_versions", "kb_feedback", "kb_article_stats_daily", "kb_daily_stats"} {
		tx, done := issTx(e, t, wsA, idOf(wsA, "u3"), "internal")
		_, err := tx.Exec(ctx, `DELETE FROM `+tb)
		done()
		if sqlState(err) != "42501" {
			t.Errorf("draqen_app DELETE on %s: %v", tb, err)
		}
	}
	followupAppStats(t, e)
	followupRollup(t, e)
	followupCascade(t, e)
}

func followupAppStats(t *testing.T, e *env) {
	ctx := context.Background()
	for _, tb := range []string{"kb_article_stats_daily", "kb_daily_stats"} {
		for _, q := range []string{`INSERT INTO ` + tb + ` (workspace_id) VALUES ($1)`, `UPDATE ` + tb + ` SET workspace_id = workspace_id WHERE workspace_id = $1`} {
			tx, done := issTx(e, t, wsA, idOf(wsA, "u3"), "internal")
			_, err := tx.Exec(ctx, q, wsA)
			done()
			if sqlState(err) != "42501" {
				t.Errorf("draqen_app %q: %v", q, err)
			}
		}
	}

}

func followupRollup(t *testing.T, e *env) {
	ctx := context.Background()
	// draqen_rollup writes the KB stats of the context workspace and nothing of another one
	ru := e.conn(t, "draqen_rollup", "draqen")
	tx, err := ru.Begin(ctx)
	if err != nil {
		t.Fatal(err)
	}
	defer tx.Rollback(ctx)
	if _, err := tx.Exec(ctx, `SELECT set_config('app.workspace_id', $1, true)`, wsA.String()); err != nil {
		t.Fatal(err)
	}
	art := idOf(wsA, "fka")
	steps := []string{
		`INSERT INTO kb_daily_stats (workspace_id, stat_date, language, channel) VALUES ($1, current_date, 'en', 'public')`,
		`UPDATE kb_daily_stats SET channel = channel WHERE workspace_id = $1`,
		`DELETE FROM kb_daily_stats WHERE workspace_id = $1`,
		`INSERT INTO kb_article_stats_daily (workspace_id, article_id, stat_date, channel) VALUES ($1, '` + art.String() + `', current_date, 'public')`,
		`UPDATE kb_article_stats_daily SET views = views + 1 WHERE workspace_id = $1`,
		`DELETE FROM kb_article_stats_daily WHERE workspace_id = $1`,
	}
	for _, q := range steps {
		if _, err := tx.Exec(ctx, q, wsA); err != nil {
			t.Errorf("draqen_rollup %q: %v", q, err)
		}
	}
	for _, tb := range []string{"kb_daily_stats", "kb_article_stats_daily"} {
		sp := `SAVEPOINT s_` + tb
		if _, err := tx.Exec(ctx, sp); err != nil {
			t.Fatal(err)
		}
		q := `INSERT INTO kb_daily_stats (workspace_id, stat_date, language, channel) VALUES ($1, current_date, 'en', 'public')`
		if tb == "kb_article_stats_daily" {
			q = `INSERT INTO kb_article_stats_daily (workspace_id, article_id, stat_date, channel) VALUES ($1, '` + idOf(wsB, "fka").String() + `', current_date, 'public')`
		}
		_, err := tx.Exec(ctx, q, wsB)
		if sqlState(err) != "42501" {
			t.Errorf("draqen_rollup writes %s of another workspace: %v", tb, err)
		}
		if _, err := tx.Exec(ctx, `ROLLBACK TO SAVEPOINT s_`+tb); err != nil {
			t.Fatal(err)
		}
	}
}

func followupCascade(t *testing.T, e *env) {
	ctx := context.Background()
	// a parent delete by draqen_app still removes the history rows (foreign key actions run as the table owner)
	tx, done := issTx(e, t, wsA, idOf(wsA, "u3"), "internal")
	defer done()
	for _, c := range [][3]string{{"documents", "doc", "document_versions,doc_snapshots"}, {"cycles", "cy1", "cycle_snapshots"}, {"projects", "pa", "project_snapshots"}} {
		if _, err := tx.Exec(ctx, `DELETE FROM `+c[0]+` WHERE id = md5($1 || $2::text)::uuid`, wsA.String(), c[1]); err != nil {
			t.Errorf("delete %s: %v", c[0], err)
			continue
		}
		for _, h := range strings.Split(c[2], ",") {
			var n int
			if err := tx.QueryRow(ctx, `SELECT count(*) FROM `+h).Scan(&n); err != nil || n != 0 {
				t.Errorf("%s after parent delete: %d (%v)", h, n, err)
			}
		}
	}
}

func TestPlanningFollowupSearchPath(t *testing.T) {
	e := setup(t)
	e.planFixture(t)
	su := e.conn(t, "postgres", "draqen")
	var cfg string
	if err := su.QueryRow(context.Background(), `SELECT array_to_string(proconfig, ',') FROM pg_proc WHERE oid = 'kb_public_search(uuid, text, text, int)'::regprocedure`).Scan(&cfg); err != nil {
		t.Fatal(err)
	}
	if cfg != "search_path=pg_catalog, pg_temp" || strings.Contains(cfg, "public") {
		t.Errorf("kb_public_search proconfig %q", cfg)
	}
	var execPublic, execApp bool
	if err := su.QueryRow(context.Background(), `SELECT has_function_privilege('draqen_public', 'kb_public_search(uuid, text, text, int)', 'EXECUTE'), has_function_privilege('draqen_app', 'kb_public_search(uuid, text, text, int)', 'EXECUTE')`).Scan(&execPublic, &execApp); err != nil {
		t.Fatal(err)
	}
	if !execPublic || execApp {
		t.Errorf("EXECUTE draqen_public=%v draqen_app=%v", execPublic, execApp)
	}
}
