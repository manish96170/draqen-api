//go:build dbtest

package article_test

import (
	"strconv"
	"strings"
	"testing"

	"github.com/google/uuid"

	"github.com/manish96170/draqen-api/internal/kb/article"
	"github.com/manish96170/draqen-api/internal/platform/authz"
)

// addVersions gives the article n more frozen versions (as a restore or snapshot would leave them).
func (r *rig) addVersions(t *testing.T, ws uuid.UUID, a article.Article, from, to int) {
	t.Helper()
	r.owner(t, ws, `INSERT INTO kb_article_versions (id, workspace_id, article_id, version_no, state, title, body_json, body_text, audience)
  SELECT gen_random_uuid(), ':WS:'::uuid, '`+a.ID.String()+`'::uuid, n, 'draft', 'v' || n,
    ('{"schema":1,"doc":{"type":"doc","content":[{"type":"paragraph","content":[{"type":"text","text":"v' || n || '"}]}]}}')::jsonb, 'v' || n, 'internal'
  FROM generate_series(`+itoa(from)+`, `+itoa(to)+`) n`)
}

func itoa(n int) string { return strconv.Itoa(n) }

func TestVersionsReadAgainstTheDatabase(t *testing.T) {
	ws, other := uid("kb08/a"), uid("kb08/b")
	r := newRig(t, ws, other)
	a := r.create(t, ws, article.CreateInput{Title: "Mine"})
	b := r.create(t, ws, article.CreateInput{Title: "Theirs"})
	r.addVersions(t, ws, a, 2, 25)
	r.addVersions(t, ws, b, 2, 3)
	foreign := r.create(t, other, article.CreateInput{Title: "Foreign"})
	r.addVersions(t, other, foreign, 2, 3)
	actor := internal(ws)

	p, err := r.svc.ListVersions(r.ctx, actor, article.VersionsQuery{ID: a.ID, First: 10})
	if err != nil || len(p.Nodes) != 10 || !p.HasNext || p.Nodes[0].VersionNo != 25 || p.Nodes[0].Body != nil {
		t.Fatalf("first page: %+v %v", p, err)
	}
	p2, err := r.svc.ListVersions(r.ctx, actor, article.VersionsQuery{ID: a.ID, First: 100, After: p.EndCursor})
	if err != nil || len(p2.Nodes) != 15 || p2.HasNext || p2.Nodes[0].VersionNo != 15 || p2.Nodes[14].VersionNo != 1 {
		t.Fatalf("second page: %+v %v", p2, err)
	}
	v, err := r.svc.GetVersion(r.ctx, actor, article.VersionQuery{ID: a.ID, VersionNo: 7})
	if err != nil || v.Title != "v7" || v.Body == nil || !strings.Contains(string(v.Body.JSON), `"v7"`) {
		t.Fatalf("get: %+v %v", v, err)
	}
	d, err := r.svc.DiffVersions(r.ctx, actor, article.DiffQuery{ID: a.ID, From: 7, To: 8})
	if err != nil || len(d.Changes) != 1 || d.Changes[0].Op != "changed" || !d.TitleChanged {
		t.Fatalf("diff: %+v %v", d, err)
	}
	for name, err := range map[string]error{
		"number of another article": func() error {
			_, e := r.svc.GetVersion(r.ctx, actor, article.VersionQuery{ID: a.ID, VersionNo: 99})
			return e
		}(),
		"diff across numbers": func() error {
			_, e := r.svc.DiffVersions(r.ctx, actor, article.DiffQuery{ID: b.ID, From: 1, To: 25})
			return e
		}(),
		"article of another tenant": func() error {
			_, e := r.svc.ListVersions(r.ctx, actor, article.VersionsQuery{ID: foreign.ID})
			return e
		}(),
		"foreign get": func() error {
			_, e := r.svc.GetVersion(r.ctx, actor, article.VersionQuery{ID: foreign.ID, VersionNo: 1})
			return e
		}(),
	} {
		if code(err) != "not_found" {
			t.Errorf("%s: %v", name, err)
		}
	}
	if err := r.svc.Delete(r.ctx, actor, article.DeleteInput{ID: a.ID, ExpectedVersion: a.Version}); err != nil {
		t.Fatal(err)
	}
	if _, err := r.svc.ListVersions(r.ctx, actor, article.VersionsQuery{ID: a.ID}); code(err) != "not_found" {
		t.Errorf("deleted article: %v", err)
	}
}

func TestVersionsReadRealAuthorizer(t *testing.T) {
	r, ws := realRig(t, "kb08/authz", map[string][]authz.Cell{"author": cellsAuthor, "author2": cellsAuthor, "pub": cellsPublisher, "reader": cellsReader, "cust": cellsCustomer})
	a, err := r.svc.Create(r.ctx, as(ws, "author"), article.CreateInput{Title: "A"})
	if err != nil {
		t.Fatal(err)
	}
	if _, err := r.svc.ListVersions(r.ctx, as(ws, "author"), article.VersionsQuery{ID: a.ID}); err != nil {
		t.Errorf("the creator: %v", err)
	}
	for tag, want := range map[string]string{"author2": "not_found", "pub": "forbidden", "reader": "forbidden", "cust": "forbidden"} {
		if _, err := r.svc.ListVersions(r.ctx, as(ws, tag), article.VersionsQuery{ID: a.ID}); code(err) != want {
			t.Errorf("%s: %v, want %s", tag, err, want)
		}
	}
}
