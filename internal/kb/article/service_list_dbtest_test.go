//go:build dbtest

package article_test

import (
	"fmt"
	"testing"

	"github.com/manish96170/draqen-api/internal/kb"
	"github.com/manish96170/draqen-api/internal/kb/article"
)

func TestAuthorListSeesDraftsAndGetDraftViewIsAuthorsOnly(t *testing.T) {
	f := newFixture(t, "author")
	r := f.r
	p, err := r.svc.List(r.ctx, internal(f.ws), article.ListQuery{First: 250})
	if err != nil {
		t.Fatal(err)
	}
	got := map[string]bool{}
	for _, n := range p.Nodes {
		got[n.Title] = true
	}
	for _, want := range []string{"draft", "intNoCat", "inReview", "archived", "pubA", "inDelCat"} {
		if !got[want] {
			t.Errorf("author list misses %q", want)
		}
	}
	if got["deleted"] {
		t.Error("a deleted article is listed without include_deleted")
	}
	p, _ = r.svc.List(r.ctx, internal(f.ws), article.ListQuery{First: 250, IncludeDeleted: true})
	found := false
	for _, n := range p.Nodes {
		found = found || n.Title == "deleted"
	}
	if !found {
		t.Error("include_deleted must list the deleted article")
	}
	id := r.ownerIDOf(t, f.ws, "draft")
	a, err := r.svc.Get(r.ctx, internal(f.ws), article.GetQuery{ID: id, View: "draft"})
	if err != nil || a.Draft == nil || a.Title != "draft" {
		t.Fatalf("author draft view: %+v %v", a, err)
	}
	if _, err = r.svc.Get(r.ctx, internal(f.ws), article.GetQuery{ID: id}); code(err) != "not_found" {
		t.Fatalf("the published view of a draft: %v", err)
	}
	for _, who := range []string{"customer", "guest"} {
		actor := customer(f.ws, 2)
		if who == "guest" {
			actor = guest(f.ws)
		}
		if _, err = r.svc.Get(r.ctx, actor, article.GetQuery{ID: id, View: "draft"}); code(err) != "not_found" {
			t.Fatalf("%s view=draft: %v", who, err)
		}
	}
	r.auth.DenyAtoms(article.AtomAuthor, article.AtomReview, article.AtomPublish)
	if _, err = r.svc.Get(r.ctx, internal(f.ws), article.GetQuery{ID: id, View: "draft"}); code(err) != "not_found" {
		t.Fatalf("an internal reader without author atoms asking for the draft: %v", err)
	}
	p, _ = r.svc.List(r.ctx, internal(f.ws), article.ListQuery{First: 250})
	for _, n := range p.Nodes {
		if n.Title == "draft" || n.Status != kb.StatusPublished {
			t.Fatalf("an internal reader without author atoms listed %q (%s)", n.Title, n.Status)
		}
	}
}

func TestListFiltersAndKeysetPagination(t *testing.T) {
	ws := uid("listf")
	r := newRig(t, ws)
	cat := r.cat(t, ws, "Cat", kb.AudiencePublic, nil)
	for i := 0; i < 7; i++ {
		in := article.CreateInput{Title: fmt.Sprintf("Item %02d", i), Tags: []string{"all", fmt.Sprintf("n%d", i%2)}}
		if i%3 == 0 {
			in.CategoryID, in.Audience = &cat.ID, kb.AudienceCustomers
		}
		r.create(t, ws, in)
	}
	r.create(t, ws, article.CreateInput{Title: "Zed", Language: "de"})
	list := func(q article.ListQuery) article.Page {
		t.Helper()
		p, err := r.svc.List(r.ctx, internal(ws), q)
		if err != nil {
			t.Fatalf("%+v: %v", q, err)
		}
		return p
	}
	for name, tc := range map[string]struct {
		q article.ListQuery
		n int
	}{
		"all": {article.ListQuery{}, 8}, "audience": {article.ListQuery{Audience: kb.AudienceCustomers}, 3}, "category": {article.ListQuery{CategoryID: &cat.ID}, 3},
		"language": {article.ListQuery{Language: "de"}, 1}, "tag": {article.ListQuery{Tag: "N1"}, 3}, "status": {article.ListQuery{Statuses: []kb.Status{kb.StatusPublished}}, 0},
		"draft state": {article.ListQuery{DraftState: "draft"}, 8}, "q": {article.ListQuery{Q: "item 0"}, 7}, "owner": {article.ListQuery{OwnerID: ptr(uid("nobody"))}, 0},
		"needs translation": {article.ListQuery{NeedsTranslationTo: "fr"}, 8}, "needs de": {article.ListQuery{NeedsTranslationTo: "de"}, 7},
	} {
		if got := len(list(tc.q).Nodes); got != tc.n {
			t.Errorf("%s: %d rows, want %d", name, got, tc.n)
		}
	}
	for _, order := range []string{"updated_at", "published_at", "title", "view_count", "helpful_no", "review_due_at"} {
		seen, after, pages := map[string]bool{}, "", 0
		for {
			p := list(article.ListQuery{First: 3, After: after, OrderBy: order})
			pages++
			for _, n := range p.Nodes {
				if seen[n.Title] {
					t.Fatalf("%s: %q on two pages", order, n.Title)
				}
				seen[n.Title] = true
			}
			if !p.HasNext {
				break
			}
			after = p.EndCursor
		}
		if len(seen) != 8 || pages != 3 {
			t.Errorf("%s: %d rows in %d pages", order, len(seen), pages)
		}
	}
	if p := list(article.ListQuery{OrderBy: "title", First: 100}); p.Nodes[0].Title != "Item 00" || p.Nodes[7].Title != "Zed" {
		t.Errorf("title order: %q ... %q", p.Nodes[0].Title, p.Nodes[7].Title)
	}
}

func TestCursorIsBoundToTheQueryAndTheViewer(t *testing.T) {
	ws := uid("cursor")
	r := newRig(t, ws)
	for i := 0; i < 4; i++ {
		r.create(t, ws, article.CreateInput{Title: fmt.Sprintf("T%d", i)})
	}
	p, err := r.svc.List(r.ctx, internal(ws), article.ListQuery{First: 2})
	if err != nil || p.EndCursor == "" || !p.HasNext {
		t.Fatalf("%+v %v", p, err)
	}
	for name, q := range map[string]article.ListQuery{
		"other order": {First: 2, After: p.EndCursor, OrderBy: "title"}, "other filter": {First: 2, After: p.EndCursor, Language: "de"},
		"forged": {First: 2, After: p.EndCursor + "x"}, "garbage": {First: 2, After: "abc"},
	} {
		if _, err := r.svc.List(r.ctx, internal(ws), q); code(err) != "cursor_invalid" {
			t.Errorf("%s: %v", name, err)
		}
	}
	if _, err = r.svc.List(r.ctx, customer(ws, 1), article.ListQuery{First: 2, After: p.EndCursor}); code(err) != "cursor_invalid" {
		t.Errorf("a cursor of another viewer: %v", err)
	}
	for _, q := range []article.ListQuery{{First: -1}, {First: 251}, {OrderBy: "nope"}, {Audience: "x"}, {DraftState: "x"}} {
		if _, err := r.svc.List(r.ctx, internal(ws), q); err == nil {
			t.Errorf("%+v accepted", q)
		}
	}
}

func TestListRLSIsolatesWorkspaces(t *testing.T) {
	a, b := uid("rlsa"), uid("rlsb")
	r := newRig(t, a, b)
	r.create(t, a, article.CreateInput{Title: "A one"})
	r.create(t, b, article.CreateInput{Title: "B one"})
	pa, _ := r.svc.List(r.ctx, internal(a), article.ListQuery{})
	pb, _ := r.svc.List(r.ctx, internal(b), article.ListQuery{})
	if len(pa.Nodes) != 1 || pa.Nodes[0].Title != "A one" || len(pb.Nodes) != 1 || pb.Nodes[0].Title != "B one" {
		t.Fatalf("a: %v b: %v", pa.Nodes, pb.Nodes)
	}
	ida := r.ownerIDOf(t, a, "A one")
	if _, err := r.svc.Update(r.ctx, internal(b), article.UpdateInput{ID: ida, ExpectedVersion: 1, Title: ptr("x")}); code(err) != "not_found" {
		t.Fatalf("update across workspaces: %v", err)
	}
}

func TestTranslationsOfAGroupAreListedOnlyWhenVisible(t *testing.T) {
	ws := uid("transl")
	r := newRig(t, ws)
	cat := r.cat(t, ws, "P", kb.AudiencePublic, nil)
	en := r.create(t, ws, article.CreateInput{Title: "Hello", Audience: kb.AudiencePublic, CategoryID: &cat.ID})
	de := r.create(t, ws, article.CreateInput{Title: "Hallo", Language: "de", Audience: kb.AudiencePublic, CategoryID: &cat.ID, TranslationGroupID: &en.TranslationGroupID})
	if _, err := r.svc.Create(r.ctx, internal(ws), article.CreateInput{Title: "Again", TranslationGroupID: &en.TranslationGroupID}); code(err) != article.CodeTranslationDup {
		t.Fatalf("a language exists once per group: %v", err)
	}
	r.publish(t, ws, en.ID)
	a, err := r.svc.Get(r.ctx, customer(ws, 1), article.GetQuery{ID: en.ID})
	if err != nil || len(a.Translations) != 1 || a.Translations[0].Language != "en" {
		t.Fatalf("before the sibling is published: %+v %v", a.Translations, err)
	}
	r.publish(t, ws, de.ID)
	a, _ = r.svc.Get(r.ctx, customer(ws, 1), article.GetQuery{ID: en.ID})
	if len(a.Translations) != 2 || a.ResolvedLanguage != "en" {
		t.Fatalf("translations %+v", a.Translations)
	}
	a, err = r.svc.Get(r.ctx, customer(ws, 1), article.GetQuery{ID: en.ID, Language: "de"})
	if err != nil || a.Language != "de" || a.ResolvedLanguage != "de" || a.Title != "Hallo" {
		t.Fatalf("resolved sibling: %+v %v", a.Title, err)
	}
}
