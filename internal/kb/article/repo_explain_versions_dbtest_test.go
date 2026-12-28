//go:build dbtest

package article

import (
	"context"
	"strings"
	"testing"
	"time"

	"github.com/google/uuid"

	"github.com/manish96170/draqen-api/internal/platform/clock"
	"github.com/manish96170/draqen-api/internal/platform/db"
	"github.com/manish96170/draqen-api/internal/platform/testkit"
)

// The version list must be served by an index on (workspace_id, article_id, version_no): ix_kb_article_versions_history or the unique key of
// the article. 40,000 version rows are seeded (a neighbour workspace holds most), the table is analysed and the real statements are explained.
const versionsSeed = `SELECT set_config('app.workspace_id', ':WS:', false);
ALTER TABLE workspaces NO FORCE ROW LEVEL SECURITY;
INSERT INTO workspaces (id, slug, name, security_policy) VALUES (':WS:', 'w-' || replace(':WS:', '-', ''), 'W', '{}');
ALTER TABLE workspaces FORCE ROW LEVEL SECURITY;
INSERT INTO kb_translation_groups (id, workspace_id, default_language, kind) SELECT md5(':WS:' || 'grp' || g)::uuid, ':WS:', 'en', 'article' FROM generate_series(1, 200) g;
INSERT INTO kb_articles (id, workspace_id, translation_group_id, language, slug, audience, status, title, tags, etag)
  SELECT md5(':WS:' || 'a' || g)::uuid, ':WS:', md5(':WS:' || 'grp' || g)::uuid, 'en', 'slug-' || g, 'internal', 'draft', 'T' || g, '{}'::text[], 'e' FROM generate_series(1, 200) g;
INSERT INTO kb_article_versions (id, workspace_id, article_id, version_no, state, title, body_json, body_text, audience)
  SELECT md5(':WS:' || a || '/' || n)::uuid, ':WS:'::uuid, md5(':WS:' || 'a' || a)::uuid, n, 'draft', 'v' || n, '{}'::jsonb, '', 'internal'
  FROM generate_series(1, 200) a, generate_series(1, :N:) n;
ANALYZE kb_article_versions;`

func TestVersionListUsesAnIndex(t *testing.T) {
	tdb := testkit.NewDB(t)
	ws := uuid.NewSHA1(uuid.NameSpaceOID, []byte("kb08/explain"))
	for _, w := range []struct {
		id uuid.UUID
		n  string
	}{{ws, "20"}, {uuid.NewSHA1(uuid.NameSpaceOID, []byte("kb08/explain/big")), "180"}} {
		tdb.OwnerExec(t, strings.NewReplacer(":WS:", w.id.String(), ":N:", w.n).Replace(versionsSeed))
	}
	h, err := db.Open(context.Background(), db.Config{Mode: db.ModePG, Profile: db.ProfileTest, AppDSN: tdb.DSN(), PoolMax: 4, ConnectTimeout: 5 * time.Second}, clock.System())
	if err != nil {
		t.Fatal(err)
	}
	t.Cleanup(h.Close)
	art := mustUUID(t, tdb, ws, `SELECT md5('`+ws.String()+`a7')::uuid`)
	for name, tc := range map[string]struct {
		sql  string
		args []any
	}{
		"first page":  {sqlVersionsFirst, []any{ws, art, 21}},
		"after":       {sqlVersionsBefore, []any{ws, art, 21, 10}},
		"one version": {sqlVersionOne, []any{ws, art, 5}},
		"live check":  {sqlLiveArticle, []any{ws, art}},
	} {
		plan := explainSQL(t, h, ws, tc.sql, tc.args)
		if strings.Contains(plan, "Seq Scan on kb_article_versions") || strings.Contains(plan, "Seq Scan on kb_articles") {
			t.Errorf("%s: sequential scan:\n%s", name, plan)
		}
		if !strings.Contains(plan, "Index") {
			t.Errorf("%s: no index in the plan:\n%s", name, plan)
		}
	}
}

func explainSQL(t *testing.T, h db.DB, ws uuid.UUID, sql string, args []any) string {
	t.Helper()
	var plan strings.Builder
	err := h.WithTx(context.Background(), db.TxOptions{Workspace: ws, ReadOnly: true}, func(ctx context.Context, tx db.Tx) error {
		rows, err := tx.Query(ctx, "EXPLAIN "+sql, args...)
		if err != nil {
			return err
		}
		defer rows.Close()
		for rows.Next() {
			var line string
			if err = rows.Scan(&line); err != nil {
				return err
			}
			plan.WriteString(line + "\n")
		}
		return rows.Err()
	})
	if err != nil {
		t.Fatal(err)
	}
	return plan.String()
}
