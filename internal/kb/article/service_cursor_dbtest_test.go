//go:build dbtest

package article_test

import (
	"fmt"
	"testing"

	"github.com/manish96170/draqen-api/internal/kb"
	"github.com/manish96170/draqen-api/internal/kb/article"
)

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

// P2-10: the cursor is bound to the actor, not only to the viewer class.
func TestCursorOfOneActorIsRejectedForAnother(t *testing.T) {
	ws := uid("cursoractor")
	r := newRig(t, ws)
	for i := 0; i < 3; i++ {
		r.create(t, ws, article.CreateInput{Title: fmt.Sprintf("T%d", i)})
	}
	p, err := r.svc.List(r.ctx, internal(ws), article.ListQuery{First: 1})
	if err != nil || p.EndCursor == "" {
		t.Fatalf("%+v %v", p, err)
	}
	other := internal(ws)
	other.UserID = uid("someone-else")
	if _, err = r.svc.List(r.ctx, other, article.ListQuery{First: 1, After: p.EndCursor}); code(err) != "cursor_invalid" {
		t.Fatalf("another internal user reusing the cursor: %v", err)
	}
	if _, err = r.svc.List(r.ctx, internal(ws), article.ListQuery{First: 1, After: p.EndCursor}); err != nil {
		t.Fatalf("the same actor: %v", err)
	}
	c1, c2 := customer(ws, 1), customer(ws, 3)
	pc, err := r.svc.List(r.ctx, c1, article.ListQuery{First: 1})
	if err != nil {
		t.Fatal(err)
	}
	if pc.EndCursor != "" {
		if _, err = r.svc.List(r.ctx, c2, article.ListQuery{First: 1, After: pc.EndCursor}); code(err) != "cursor_invalid" {
			t.Fatalf("another customer reusing the cursor: %v", err)
		}
	}
}

// R2-P2-7: the cursor is validated first, always: an internal tag filter of a reader (empty page) does not skip it.
func TestCursorIsValidatedEvenWhenTheTagFilterIsHidden(t *testing.T) {
	ws := uid("cursorhidden")
	r := newRig(t, ws)
	for i := 0; i < 3; i++ {
		r.create(t, ws, article.CreateInput{Title: fmt.Sprintf("T%d", i)})
	}
	c := customer(ws, 1)
	good, err := r.svc.List(r.ctx, internal(ws), article.ListQuery{First: 1})
	if err != nil || good.EndCursor == "" {
		t.Fatal(err)
	}
	for name, after := range map[string]string{"malformed": "abc", "tampered": good.EndCursor + "x", "foreign actor": good.EndCursor} {
		if _, err := r.svc.List(r.ctx, c, article.ListQuery{Tag: "_secret", After: after}); code(err) != "cursor_invalid" {
			t.Errorf("%s with a hidden tag: %v", name, err)
		}
	}
	if p, err := r.svc.List(r.ctx, c, article.ListQuery{Tag: "_secret"}); err != nil || len(p.Nodes) != 0 {
		t.Fatalf("without a cursor the hidden tag is an empty page: %v", err)
	}
}
