//go:build dbtest

package article_test

import (
	"testing"

	"github.com/manish96170/draqen-api/internal/kb"
	"github.com/manish96170/draqen-api/internal/kb/article"
	"github.com/manish96170/draqen-api/internal/platform/reqctx"
)

// P1-2: the authoring filters are not available to a viewer who is not an internal author. A customer (with the real engine a 403) and an internal user WITHOUT kb.read.internal (an authoring atom but no internal read) is restricted: the
// filters are a validation error that does not depend on the data, and an internal-tag filter is an empty page like an absent tag.
func TestFiltersAreClosedToViewersWhoAreNotAuthors(t *testing.T) {
	f := newFixture(t, "probe")
	r, c := f.r, customer(f.ws, 2)
	r.owner(t, f.ws, `UPDATE kb_articles SET tags = ARRAY['_secret', 'open'] WHERE title = 'intA'; UPDATE kb_articles SET tags = ARRAY['open'] WHERE title = 'pubA'`)
	grp, owner := uid("nogroup"), uid("noowner")
	qs := map[string]article.ListQuery{
		"status draft": {Statuses: []kb.Status{kb.StatusDraft}}, "draft_state": {DraftState: "draft"}, "owner": {OwnerID: &owner},
		"review_due": {ReviewDue: "overdue"}, "needs_translation_to": {NeedsTranslationTo: "de"}, "stale_translation": {StaleTranslation: true},
		"translation_group": {TranslationGroupID: &grp}, "include_deleted": {IncludeDeleted: true}, "tag": {Tag: "_secret"}, "absent tag": {Tag: "_none"},
	}
	// the permissive stub lets a customer reach the filters (the real engine answers 403, TestOperationPermissionsFollowTheContractWithTheRealAuthorizer):
	// every authoring filter is the same data-independent validation error, an internal tag is an empty page like an absent tag.
	for name, q := range qs {
		if name == "tag" || name == "absent tag" {
			continue
		}
		if _, err := r.svc.List(r.ctx, c, q); code(err) != "not_available" {
			t.Errorf("%s: a customer got %v, want not_available", name, err)
		}
	}
	ch, e1 := r.svc.List(r.ctx, c, qs["tag"])
	ca, e2 := r.svc.List(r.ctx, c, qs["absent tag"])
	if e1 != nil || e2 != nil || len(ch.Nodes) != 0 || len(ca.Nodes) != 0 || ch.EndCursor != ca.EndCursor {
		t.Fatalf("a customer probing an internal tag: %+v %v / %+v %v", ch, e1, ca, e2)
	}
	r.auth.DenyAtoms(article.AtomReadInternal)
	for name, q := range qs {
		if name == "tag" || name == "absent tag" {
			continue
		}
		if _, err := r.svc.List(r.ctx, internal(f.ws), q); code(err) != "not_available" {
			t.Errorf("%s: a restricted internal user got %v, want not_available", name, err)
		}
	}
	hidden, err1 := r.svc.List(r.ctx, internal(f.ws), article.ListQuery{Tag: "_secret"})
	absent, err2 := r.svc.List(r.ctx, internal(f.ws), article.ListQuery{Tag: "_none"})
	if err1 != nil || err2 != nil || len(hidden.Nodes) != 0 || hidden.HasNext != absent.HasNext || hidden.EndCursor != absent.EndCursor || len(absent.Nodes) != 0 {
		t.Fatalf("internal tag probe: %+v %v / %+v %v", hidden, err1, absent, err2)
	}
}

func TestListIsForbiddenWithoutAnAuthoringAtom(t *testing.T) {
	f := newFixture(t, "listforbidden")
	f.r.auth.DenyAtoms(article.AtomAuthor, article.AtomReview, article.AtomPublish)
	for _, a := range []reqctx.Actor{internal(f.ws), customer(f.ws, 1), guest(f.ws)} {
		if _, err := f.r.svc.List(f.r.ctx, a, article.ListQuery{}); code(err) != "forbidden" {
			t.Errorf("%s: %v", a.MemberType, err)
		}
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
