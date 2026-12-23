//go:build dbtest

package article_test

import (
	"errors"
	"strings"
	"testing"

	"github.com/manish96170/draqen-api/internal/kb"
	"github.com/manish96170/draqen-api/internal/kb/article"
	"github.com/manish96170/draqen-api/internal/kb/category"
	"github.com/manish96170/draqen-api/internal/platform/apperr"
)

func asAppErr(err error) *apperr.Error {
	var ae *apperr.Error
	if errors.As(err, &ae) {
		return ae
	}
	return nil
}

func catInput(name string, aud kb.Audience) category.CreateInput {
	return category.CreateInput{Name: name, Audience: aud}
}

// P1-6: restore needs a positive expected_version (RULE-11); a stale one is 409.
func TestRestoreRequiresAPositiveVersionAndAStaleOneConflicts(t *testing.T) {
	ws := uid("restorever")
	r := newRig(t, ws)
	a := r.create(t, ws, article.CreateInput{Title: "R"})
	if err := r.svc.Delete(r.ctx, internal(ws), article.DeleteInput{ID: a.ID, ExpectedVersion: 1}); err != nil {
		t.Fatal(err)
	}
	for _, v := range []int{0, -1} {
		if _, err := r.svc.Restore(r.ctx, internal(ws), article.RestoreInput{ID: a.ID, ExpectedVersion: v}); code(err) != "required" {
			t.Fatalf("version %d accepted: %v", v, err)
		} else if ae := asAppErr(err); ae == nil || len(ae.Fields) != 1 || ae.Fields[0].Path != "expected_version" {
			t.Fatalf("version %d: want a validation error on expected_version, got %+v", v, ae)
		}
	}
	if _, err := r.svc.Restore(r.ctx, internal(ws), article.RestoreInput{ID: a.ID, ExpectedVersion: 1}); code(err) != "conflict" {
		t.Fatalf("stale restore: %v", err)
	}
	if out, err := r.svc.Restore(r.ctx, internal(ws), article.RestoreInput{ID: a.ID, ExpectedVersion: 2}); err != nil || out.Status != kb.StatusDraft {
		t.Fatalf("restore at the current version: %v", err)
	}
}

// P1-7: the whole envelope of an internal draft carries neither its title, slug nor path.
func TestEnvelopeOfAnInternalDraftLeaksNoTitleSlugOrPath(t *testing.T) {
	ws := uid("envleak")
	r := newRig(t, ws)
	cat := r.cat(t, ws, "Hidden Category", kb.AudienceInternal, nil)
	a := r.create(t, ws, article.CreateInput{Title: "Project Falcon Merger", CategoryID: &cat.ID})
	if _, err := r.svc.Update(r.ctx, internal(ws), article.UpdateInput{ID: a.ID, ExpectedVersion: 1, Tags: article.Some([]string{"x"})}); err != nil {
		t.Fatal(err)
	}
	cn := r.tdb.OwnerConn(t)
	if _, err := cn.Exec(bg, `SELECT set_config('app.workspace_id', $1, false)`, ws.String()); err != nil {
		t.Fatal(err)
	}
	rows, err := cn.Query(bg, `SELECT type, envelope::text FROM outbox WHERE workspace_id = $1 AND type LIKE 'kb_article.%'`, ws)
	if err != nil {
		t.Fatal(err)
	}
	defer rows.Close()
	n := 0
	for rows.Next() {
		var typ, env string
		if err = rows.Scan(&typ, &env); err != nil {
			t.Fatal(err)
		}
		n++
		low := strings.ToLower(env)
		for _, secret := range []string{"falcon", "merger", "project-falcon", "hidden-category", a.Slug} {
			if strings.Contains(low, secret) {
				t.Errorf("%s envelope contains %q: %s", typ, secret, env)
			}
		}
	}
	if n < 2 {
		t.Fatalf("%d article envelopes inspected", n)
	}
}

// P2-8: a unique violation on restore is reported by the constraint that was violated.
func TestRestoreCollisionNamesTheRealConflict(t *testing.T) {
	ws := uid("restorecoll")
	r := newRig(t, ws)
	a := r.create(t, ws, article.CreateInput{Title: "Original", Slug: "orig"})
	if err := r.svc.Delete(r.ctx, internal(ws), article.DeleteInput{ID: a.ID, ExpectedVersion: 1}); err != nil {
		t.Fatal(err)
	}
	r.create(t, ws, article.CreateInput{Title: "Replacement", Slug: "repl", TranslationGroupID: &a.TranslationGroupID})
	if _, err := r.svc.Restore(r.ctx, internal(ws), article.RestoreInput{ID: a.ID, ExpectedVersion: 2}); code(err) != article.CodeTranslationDup {
		t.Fatalf("a replacement of the same group and language: %v", err)
	}
	b := r.create(t, ws, article.CreateInput{Title: "B", Slug: "bee"})
	if err := r.svc.Delete(r.ctx, internal(ws), article.DeleteInput{ID: b.ID, ExpectedVersion: 1}); err != nil {
		t.Fatal(err)
	}
	r.create(t, ws, article.CreateInput{Title: "Other", Slug: "bee"})
	if _, err := r.svc.Restore(r.ctx, internal(ws), article.RestoreInput{ID: b.ID, ExpectedVersion: 2}); code(err) != kb.CodeSlugTaken {
		t.Fatalf("a taken slug: %v", err)
	}
}

// P2-12: deleting a published article emits unpublished for any audience (staff audience), customer visibility only when customers could read it.
func TestDeleteEmitsUnpublishedForEveryPublishedArticle(t *testing.T) {
	ws := uid("delevents")
	r := newRig(t, ws)
	cat := r.cat(t, ws, "Pub", kb.AudiencePublic, nil)
	pub := r.create(t, ws, article.CreateInput{Title: "Public one", Audience: kb.AudiencePublic, CategoryID: &cat.ID})
	in := r.create(t, ws, article.CreateInput{Title: "Internal one"})
	r.publish(t, ws, pub.ID)
	r.publish(t, ws, in.ID)
	for _, a := range []article.Article{pub, in} {
		if err := r.svc.Delete(r.ctx, internal(ws), article.DeleteInput{ID: a.ID, ExpectedVersion: 1}); err != nil {
			t.Fatal(err)
		}
	}
	ev := r.envelopes(t, ws, "kb_article.unpublished")
	if len(ev) != 2 {
		t.Fatalf("unpublished events %d, want one per published article", len(ev))
	}
	vis := map[string]int{}
	for _, e := range ev {
		vis[e.Visibility]++
		if !e.Audience.Internal || len(e.Audience.Customers) != 0 {
			t.Fatalf("audience %+v", e.Audience)
		}
	}
	if vis["customer"] != 1 || vis["internal"] != 1 {
		t.Fatalf("visibilities %v", vis)
	}
}
