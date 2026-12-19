//go:build dbtest

package article_test

import (
	"testing"

	"github.com/manish96170/draqen-api/internal/kb"
	"github.com/manish96170/draqen-api/internal/kb/article"
)

// P1-2: a customer cannot use the authoring filters, and cannot tell a hidden internal tag from an absent one.
func TestCustomerCannotProbeHiddenRowsThroughFilters(t *testing.T) {
	f := newFixture(t, "probe")
	r, c := f.r, customer(f.ws, 2)
	r.owner(t, f.ws, `UPDATE kb_articles SET tags = ARRAY['_secret', 'open'] WHERE title = 'intA'; UPDATE kb_articles SET tags = ARRAY['open'] WHERE title = 'pubA'`)
	grp, owner := uid("nogroup"), uid("noowner")
	for name, q := range map[string]article.ListQuery{
		"status draft": {Statuses: []kb.Status{kb.StatusDraft}}, "status archived": {Statuses: []kb.Status{kb.StatusArchived}}, "draft_state": {DraftState: "draft"},
		"owner": {OwnerID: &owner}, "review_due": {ReviewDue: "overdue"}, "needs_translation_to": {NeedsTranslationTo: "de"}, "stale_translation": {StaleTranslation: true},
		"translation_group": {TranslationGroupID: &grp}, "include_deleted": {IncludeDeleted: true},
	} {
		if _, err := r.svc.List(r.ctx, c, q); code(err) != "not_available" {
			t.Errorf("%s: a customer got %v, want a validation error that does not depend on the data", name, err)
		}
	}
	if p, err := r.svc.List(r.ctx, c, article.ListQuery{Statuses: []kb.Status{kb.StatusPublished}}); err != nil || len(p.Nodes) == 0 {
		t.Fatalf("status=published is a reader filter: %v", err)
	}
	hidden, err1 := r.svc.List(r.ctx, c, article.ListQuery{Tag: "_secret"})
	absent, err2 := r.svc.List(r.ctx, c, article.ListQuery{Tag: "_nothing-like-it"})
	if err1 != nil || err2 != nil || len(hidden.Nodes) != 0 || len(absent.Nodes) != 0 || hidden.HasNext != absent.HasNext || hidden.EndCursor != absent.EndCursor {
		t.Fatalf("internal tag probe: %+v %v / %+v %v", hidden, err1, absent, err2)
	}
	open, _ := r.svc.List(r.ctx, c, article.ListQuery{Tag: "open"})
	if len(open.Nodes) != 1 || open.Nodes[0].Title != "pubA" {
		t.Fatalf("a public tag filters visible rows: %+v", open.Nodes)
	}
	// an internal reader without authoring atoms is restricted like a customer
	r.auth.DenyAtoms(article.AtomAuthor, article.AtomReview, article.AtomPublish)
	if _, err := r.svc.List(r.ctx, internal(f.ws), article.ListQuery{DraftState: "draft"}); code(err) != "not_available" {
		t.Fatalf("an internal reader without authoring atoms: %v", err)
	}
}

// P2-9 (RULE-27): the served language is the first of [explicit, user language, workspace default] with a visible published version.
func TestLanguageFallbackFollowsTheViewersPreferenceOrder(t *testing.T) {
	ws := uid("langorder")
	r := newRig(t, ws)
	cat := r.cat(t, ws, "P", kb.AudiencePublic, nil)
	en := r.create(t, ws, article.CreateInput{Title: "Hello", Audience: kb.AudiencePublic, CategoryID: &cat.ID})
	de := r.create(t, ws, article.CreateInput{Title: "Hallo", Language: "de", Audience: kb.AudiencePublic, CategoryID: &cat.ID, TranslationGroupID: &en.TranslationGroupID})
	fr := r.create(t, ws, article.CreateInput{Title: "Bonjour", Language: "fr", Audience: kb.AudiencePublic, CategoryID: &cat.ID, TranslationGroupID: &en.TranslationGroupID})
	r.publish(t, ws, en.ID)
	r.publish(t, ws, de.ID)
	c := customer(ws, 1)
	serve := func(user, explicit string) string {
		a := c
		a.Language = user
		got, err := r.svc.Get(r.ctx, a, article.GetQuery{ID: en.ID, Language: explicit})
		if err != nil {
			t.Fatal(err)
		}
		return got.ResolvedLanguage
	}
	for name, tc := range map[string]struct{ user, explicit, want string }{
		"user language de without an explicit one":      {"de", "", "de"},
		"explicit fr is not published: user de wins":    {"de", "fr", "de"},
		"nothing preferred has a version: workspace en": {"es", "fr", "en"},
		"no preference at all: the default en":          {"", "", "en"},
		"explicit de beats the user language":           {"en", "de", "de"},
	} {
		if got := serve(tc.user, tc.explicit); got != tc.want {
			t.Errorf("%s: served %q, want %q", name, got, tc.want)
		}
	}
	_ = fr
}
