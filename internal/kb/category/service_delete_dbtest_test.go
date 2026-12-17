//go:build dbtest

package category_test

import (
	"context"
	"testing"

	"github.com/manish96170/draqen-api/internal/kb"
	"github.com/manish96170/draqen-api/internal/kb/category"
	"github.com/manish96170/draqen-api/internal/kb/visibility"
	"github.com/manish96170/draqen-api/internal/platform/db"
	"github.com/manish96170/draqen-api/internal/platform/reqctx"
)

func TestDeleteRefusesNonEmptyAndSoftDeletesEmpty(t *testing.T) {
	ws := wsID("delete")
	r := newRig(t, ws)
	root := r.create(t, ws, "Guides", nil)
	kid := r.create(t, ws, "Kid", &root.ID)
	if err := r.svc.Delete(r.ctx, actor(ws), category.DeleteInput{ID: root.ID}); code(err) != kb.CodeCategoryNotEmpty {
		t.Fatalf("delete with a child: %v", err)
	}
	r.tdb.OwnerExec(t, `SELECT set_config('app.workspace_id', '`+ws.String()+`', false);
INSERT INTO kb_translation_groups (id, workspace_id, default_language, kind) VALUES ('00000000-0000-4000-8000-0000000000a1', '`+ws.String()+`', 'en', 'article');
INSERT INTO kb_articles (id, workspace_id, category_id, translation_group_id, language, slug, audience, status, title, etag)
VALUES ('00000000-0000-4000-8000-0000000000a2', '`+ws.String()+`', '`+kid.ID.String()+`', '00000000-0000-4000-8000-0000000000a1', 'en', 'a', 'internal', 'draft', 'A', 'e');`)
	if err := r.svc.Delete(r.ctx, actor(ws), category.DeleteInput{ID: kid.ID}); code(err) != kb.CodeCategoryNotEmpty {
		t.Fatalf("delete with an article: %v", err)
	}
	r.tdb.OwnerExec(t, `SELECT set_config('app.workspace_id', '`+ws.String()+`', false); UPDATE kb_articles SET deleted_at = now() WHERE id = '00000000-0000-4000-8000-0000000000a2';`)
	if err := r.svc.Delete(r.ctx, actor(ws), category.DeleteInput{ID: kid.ID, ExpectedVersion: 1}); err != nil {
		t.Fatalf("delete empty: %v", err)
	}
	if err := r.svc.Delete(r.ctx, actor(ws), category.DeleteInput{ID: root.ID}); err != nil {
		t.Fatalf("delete root after its child: %v", err)
	}
	if err := r.svc.Delete(r.ctx, actor(ws), category.DeleteInput{ID: root.ID}); code(err) != "not_found" {
		t.Fatalf("delete twice: %v", err)
	}
	if n := r.events(t, ws, "kb_category.deleted"); n != 2 {
		t.Fatalf("deleted events = %d", n)
	}
	again := r.create(t, ws, "Guides", nil)
	if again.Path != "guides" {
		t.Fatalf("a deleted path is free again, got %q", again.Path)
	}
}

func TestListReturnsOnlyWhatTheViewerMayRead(t *testing.T) {
	ws := wsID("list")
	r := newRig(t, ws)
	pub := r.create(t, ws, "Pages", nil)
	if _, err := r.svc.Create(r.ctx, actor(ws), category.CreateInput{Name: "Staff", Audience: kb.AudienceInternal}); err != nil {
		t.Fatal(err)
	}
	r.create(t, ws, "Kid", &pub.ID)
	names := func(v visibility.Viewer, q category.ListQuery) (out []string) {
		var rows []kb.Category
		var err error
		if err = r.h.Read(reqctx.WithActor(r.ctx, actor(ws)), func(ctx context.Context, tx db.Querier) error {
			rows, err = category.PgStore{}.List(ctx, tx, ws, v, q)
			return err
		}); err != nil {
			t.Fatal(err)
		}
		for _, c := range rows {
			out = append(out, c.Path)
		}
		return out
	}
	staff := visibility.Viewer{MemberType: visibility.MemberInternal, CanReadInternal: true}
	if got := names(staff, category.ListQuery{}); len(got) != 3 {
		t.Fatalf("staff sees %v", got)
	}
	if got := names(visibility.Anonymous("en"), category.ListQuery{}); len(got) != 2 || got[0] != "pages" {
		t.Fatalf("anonymous sees %v", got)
	}
	if got := names(staff, category.ListQuery{Audience: kb.AudienceInternal}); len(got) != 1 || got[0] != "staff" {
		t.Fatalf("audience filter %v", got)
	}
	if got := names(staff, category.ListQuery{ExcludeEmpty: true}); len(got) != 0 {
		t.Fatalf("include_empty=false %v", got)
	}
	got, err := r.svc.List(reqctx.WithActor(r.ctx, actor(ws)), actor(ws), staff, category.ListQuery{Language: "en"})
	if err != nil || len(got) != 3 {
		t.Fatalf("service list %v %v", got, err)
	}
}
