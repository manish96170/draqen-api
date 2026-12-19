//go:build dbtest

package article

import (
	"context"
	"strings"
	"testing"
	"time"

	"github.com/google/uuid"

	"github.com/manish96170/draqen-api/internal/kb"
	"github.com/manish96170/draqen-api/internal/kb/visibility"
	"github.com/manish96170/draqen-api/internal/platform/clock"
	"github.com/manish96170/draqen-api/internal/platform/db"
	"github.com/manish96170/draqen-api/internal/platform/sqlb"
	"github.com/manish96170/draqen-api/internal/platform/testkit"
)

// The list filters of F13 3.2 must use the indexes of kb_articles. 40,000 rows (4,000 in the workspace under test) are seeded in the shapes the filters select on, the table is
// analysed and the real list statement (listSQL, as the service builds it) is explained. The assertion is the index NAME in the plan.
const explainSeed = `SELECT set_config('app.workspace_id', ':WS:', false);
ALTER TABLE workspaces NO FORCE ROW LEVEL SECURITY;
INSERT INTO workspaces (id, slug, name, security_policy) VALUES (':WS:', 'w-' || replace(':WS:', '-', ''), 'W', '{}');
ALTER TABLE workspaces FORCE ROW LEVEL SECURITY;
INSERT INTO kb_categories (id, workspace_id, slug, language, name, audience, sort_key, path, depth)
  SELECT md5(':WS:' || 'cat' || g)::uuid, ':WS:', 'cat' || g, 'en', 'c' || g, 'public', 'a' || g, 'cat' || g, 1 FROM generate_series(1, 40) g;
INSERT INTO kb_translation_groups (id, workspace_id, default_language, kind) SELECT md5(':WS:' || 'grp' || g)::uuid, ':WS:', 'en', 'article' FROM generate_series(1, :N:) g;
INSERT INTO kb_articles (id, workspace_id, category_id, translation_group_id, language, slug, audience, status, title, tags, etag, updated_at, published_at, published_version_id, owner_id)
  SELECT md5(':WS:' || 'a' || g)::uuid, ':WS:', md5(':WS:' || 'cat' || (1 + g % 40))::uuid, md5(':WS:' || 'grp' || g)::uuid, 'en', 'slug-' || g,
    (ARRAY['public', 'customers', 'internal'])[1 + g % 3], CASE WHEN g % 50 = 0 THEN 'published' WHEN g % 7 = 0 THEN 'archived' ELSE 'draft' END,
    'Title ' || g, ARRAY['t' || (g % 2000)], 'e', now() - (g || ' seconds')::interval, CASE WHEN g % 50 = 0 THEN now() - (g || ' seconds')::interval END,
    CASE WHEN g % 50 = 0 THEN md5(':WS:' || 'a' || g)::uuid END, NULL
  FROM generate_series(1, :N:) g;
INSERT INTO kb_article_versions (id, workspace_id, article_id, version_no, state, title, body_json, body_text, audience)
  SELECT id, ':WS:', id, 1, 'published', title, '{}', '', audience FROM kb_articles WHERE status = 'published';
ANALYZE kb_articles;
ANALYZE kb_categories;`

func explain(t *testing.T, h db.DB, ws uuid.UUID, v visibility.Viewer, author bool, in ListSpec, noSeq bool) string {
	t.Helper()
	stmt, args := sqlb.Bind(frag(func(b *sqlb.Builder) string { return listSQL(b, ws, v, author, in) }), 1)
	var plan strings.Builder
	err := h.WithTx(context.Background(), db.TxOptions{Workspace: ws, ReadOnly: true}, func(ctx context.Context, tx db.Tx) error {
		if noSeq {
			if _, err := tx.Exec(ctx, "SET LOCAL enable_seqscan = off"); err != nil {
				return err
			}
		}
		rows, err := tx.Query(ctx, "EXPLAIN "+stmt, args...)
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

func TestListFiltersUseTheirIndexes(t *testing.T) {
	tdb := testkit.NewDB(t)
	ws := uuid.NewSHA1(uuid.NameSpaceOID, []byte("kb06/explain"))
	// the workspace under test is small and a neighbour is large, as in production: a workspace-leading index is then selective.
	for _, w := range []struct {
		id uuid.UUID
		n  string
	}{{ws, "4000"}, {uuid.NewSHA1(uuid.NameSpaceOID, []byte("kb06/explain/big")), "36000"}} {
		tdb.OwnerExec(t, strings.NewReplacer(":WS:", w.id.String(), ":N:", w.n).Replace(explainSeed))
	}
	tdb.OwnerExec(t, "ANALYZE kb_articles")
	h, err := db.Open(context.Background(), db.Config{Mode: db.ModePG, Profile: db.ProfileTest, AppDSN: tdb.DSN(), PoolMax: 4, ConnectTimeout: 5 * time.Second}, clock.System())
	if err != nil {
		t.Fatal(err)
	}
	t.Cleanup(h.Close)
	cat := uuid.NewSHA1(uuid.NameSpaceOID, nil)
	cat = mustUUID(t, tdb, ws, `SELECT md5('`+ws.String()+`cat7')::uuid`)
	order := orders["updated_at"]
	now := time.Now()
	author := visibility.Viewer{MemberType: "internal", CanReadInternal: true}
	// FINDING: the GIN index ix_kb_articles_tags cannot serve the tag filter under row level security: array containment is not leakproof, so
	// the planner must evaluate the policy qual first and uses the tag only as a filter. The tag filter is therefore served by the
	// workspace-leading authoring queue index. No plan in this test relies on enable_seqscan.
	for name, tc := range map[string]struct {
		q     ListQuery
		want  string
		noSeq bool
	}{
		"status filter (authoring queue)": {ListQuery{Statuses: []kb.Status{kb.StatusArchived}}, "ix_kb_articles_queue", false},
		"category":                        {ListQuery{CategoryID: &cat}, "ix_kb_articles_category_id", false},
		"tag (RLS keeps GIN out)":         {ListQuery{Tag: "t42"}, "kb_articles_workspace_id_id_key", false},
	} {
		plan := explain(t, h, ws, author, true, ListSpec{Query: tc.q, Order: order, Limit: 51, Now: now}, tc.noSeq)
		if !strings.Contains(plan, tc.want) {
			t.Errorf("%s: the plan does not use %s:\n%s", name, tc.want, plan)
		}
		if strings.Contains(plan, "Seq Scan on kb_articles") {
			t.Errorf("%s: sequential scan of kb_articles:\n%s", name, plan)
		}
	}
	reader := visibility.Viewer{MemberType: "customer"}
	plan := explain(t, h, ws, reader, false, ListSpec{Query: ListQuery{Language: "en", Audience: kb.AudiencePublic}, Order: orders["published_at"], Limit: 51, Now: now}, false)
	if !strings.Contains(plan, "ix_kb_articles_lists") {
		t.Errorf("the customer list does not use ix_kb_articles_lists:\n%s", plan)
	}
}

func mustUUID(t *testing.T, tdb *testkit.TestDB, ws uuid.UUID, sql string) uuid.UUID {
	t.Helper()
	cn := tdb.OwnerConn(t)
	var id uuid.UUID
	if err := cn.QueryRow(context.Background(), sql).Scan(&id); err != nil {
		t.Fatal(err)
	}
	return id
}
