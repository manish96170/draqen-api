//go:build dbtest

package article_test

import (
	"strings"
	"testing"

	"github.com/google/uuid"

	"github.com/manish96170/draqen-api/internal/kb"
	"github.com/manish96170/draqen-api/internal/kb/article"
	"github.com/manish96170/draqen-api/internal/kb/category"
)

func (r *rig) cat(t *testing.T, ws uuid.UUID, name string, aud kb.Audience, parent *uuid.UUID) kb.Category {
	t.Helper()
	c, err := r.cats.Create(r.ctx, internal(ws), category.CreateInput{Name: name, Audience: aud, ParentID: parent})
	if err != nil {
		t.Fatal(err)
	}
	return c
}

func (r *rig) create(t *testing.T, ws uuid.UUID, in article.CreateInput) article.Article {
	t.Helper()
	a, err := r.svc.Create(r.ctx, internal(ws), in)
	if err != nil {
		t.Fatalf("create %q: %v", in.Title, err)
	}
	return a
}

// owner runs statements as the schema owner. :WS: in sql is replaced by ws and the workspace GUC is set first (no placeholders: the
// statements are literal, built from uuids only).
func (r *rig) owner(t *testing.T, ws uuid.UUID, sql string) {
	t.Helper()
	r.tdb.OwnerExec(t, "SELECT set_config('app.workspace_id', '"+ws.String()+"', false);\n"+strings.ReplaceAll(sql, ":WS:", ws.String()))
}

// ownerQuery runs sql as the schema owner with the workspace GUC set and scans one int.
func (r *rig) ownerInt(t *testing.T, ws uuid.UUID, sql string, args ...any) (n int) {
	t.Helper()
	cn := r.tdb.OwnerConn(t)
	if _, err := cn.Exec(bg, `SELECT set_config('app.workspace_id', $1, false)`, ws.String()); err != nil {
		t.Fatal(err)
	}
	if err := cn.QueryRow(bg, sql, args...).Scan(&n); err != nil {
		t.Fatal(err)
	}
	return n
}

// publish forces an article to the published state the way KB-07 will leave it (the publish service is not built yet). The audience guard
// trigger is switched off for the statement: the reader tests need articles wider than their category, as a bad writer would leave them.
func (r *rig) publish(t *testing.T, ws, id uuid.UUID) {
	t.Helper()
	r.owner(t, ws, `BEGIN; `+guardsOff+`
SET CONSTRAINTS ALL DEFERRED;
UPDATE kb_article_versions v SET state = 'published' FROM kb_articles a WHERE a.id = '`+id.String()+`' AND v.id = a.draft_version_id;
UPDATE kb_articles SET status = 'published', published_version_id = draft_version_id, draft_version_id = NULL, published_at = now() WHERE id = '`+id.String()+`';
SET CONSTRAINTS ALL IMMEDIATE; `+guardsOn+` COMMIT`)
}

// the guard triggers are switched off and on inside one transaction, so a failing statement rolls the switch back
const (
	guardsOff = `ALTER TABLE kb_articles DISABLE TRIGGER guard_published_audience_ins; ALTER TABLE kb_articles DISABLE TRIGGER guard_published_audience_upd; ALTER TABLE kb_categories DISABLE TRIGGER guard_published_audience;`
	guardsOn  = `ALTER TABLE kb_articles ENABLE TRIGGER guard_published_audience_ins; ALTER TABLE kb_articles ENABLE TRIGGER guard_published_audience_upd; ALTER TABLE kb_categories ENABLE TRIGGER guard_published_audience;`
)
