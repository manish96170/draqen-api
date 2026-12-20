//go:build dbtest

package article_test

import (
	"context"
	"testing"

	"github.com/manish96170/draqen-api/internal/kb/article"
	"github.com/manish96170/draqen-api/internal/kb/visibility"
	"github.com/manish96170/draqen-api/internal/platform/db"
	"github.com/manish96170/draqen-api/internal/platform/reqctx"
)

func TestOtherWorkspaceSeesNothingOfThisOne(t *testing.T) {
	f := newFixture(t, "matrixws")
	id := f.r.ownerIDOf(t, f.ws, "pubA")
	r := f.r
	r.create(t, f.other, article.CreateInput{Title: "theirs"})
	for _, a := range []reqctx.Actor{internal(f.other), guest(f.other), customer(f.other, 1)} {
		got := f.titlesOfWS(t, a)
		for _, title := range got {
			if title != "theirs" {
				t.Fatalf("%s of the other workspace sees %q", a.MemberType, title)
			}
		}
		if _, err := r.svc.Get(r.ctx, a, article.GetQuery{ID: id}); code(err) != "not_found" {
			t.Fatalf("cross-workspace get: %v", err)
		}
	}
	if got := f.titlesOfWS(t, internal(f.other)); len(got) != 1 {
		t.Fatalf("the other workspace's author sees %v, want its own article only", got)
	}
}

func (f *fixture) titlesOfWS(t *testing.T, a reqctx.Actor) []string { return f.titlesOf(t, a) }

// The anonymous reader of the public site has no actor and no authenticated session: the store gets visibility.Anonymous. It reads public,
// published, live rows of a readable chain only, for get and for list.
func TestAnonymousViewerThroughTheStore(t *testing.T) {
	f := newFixture(t, "matrixanon")
	var titles []string
	err := f.r.h.WithTx(f.r.ctx, db.TxOptions{Workspace: f.ws, ReadOnly: true}, func(ctx context.Context, tx db.Tx) error {
		rows, _, err := article.PgStore{}.List(ctx, tx, f.ws, visibility.Anonymous("en"), false, article.ListSpec{Query: article.ListQuery{}, Order: article.Order{Name: "title", Expr: "a.title", Cast: "text"}, Limit: 100})
		for _, r := range rows {
			titles = append(titles, r.Title)
		}
		for _, title := range allTitles {
			id := f.r.ownerIDOf(t, f.ws, title)
			a, gerr := article.PgStore{}.Get(ctx, tx, f.ws, visibility.Anonymous("en"), false, id)
			if gerr == nil && title != "pubA" {
				t.Errorf("anonymous got %q (%s)", title, a.Title)
			}
			if gerr != nil && title == "pubA" {
				t.Errorf("anonymous cannot get pubA: %v", gerr)
			}
		}
		return err
	})
	if err != nil || !same(titles, []string{"pubA"}) {
		t.Fatalf("anonymous list: %v %v", titles, err)
	}
}

// P2-13: "wider" is a public article in a customers category (a bad writer or an old narrowing left it published). The predicate hides it from
// every EXTERNAL viewer (anonymous, guest, customer: fail closed, RULE-4) through get and list, and shows it to an internal reader, who must be
// able to find and fix it. Whether the database should forbid the state is the OWNER proposal of the PR.
func TestArticleWiderThanItsCategoryIsHiddenFromExternalViewers(t *testing.T) {
	f := newFixture(t, "wider")
	id := f.r.ownerIDOf(t, f.ws, "wider")
	err := f.r.h.WithTx(f.r.ctx, db.TxOptions{Workspace: f.ws, ReadOnly: true}, func(ctx context.Context, tx db.Tx) error {
		if _, err := (article.PgStore{}).Get(ctx, tx, f.ws, visibility.Anonymous("en"), false, id); code(err) != "not_found" {
			t.Errorf("anonymous get: %v", err)
		}
		return nil
	})
	if err != nil {
		t.Fatal(err)
	}
	for _, a := range []reqctx.Actor{customer(f.ws, 1), customer(f.ws, 2), guest(f.ws)} {
		if _, err := f.r.svc.Get(f.r.ctx, a, article.GetQuery{ID: id}); code(err) != "not_found" {
			t.Errorf("%s get: %v", a.MemberType, err)
		}
		for _, title := range f.titlesOf(t, a) {
			if title == "wider" {
				t.Errorf("%s list returned the wider article", a.MemberType)
			}
		}
	}
	if _, err := f.r.svc.Get(f.r.ctx, internal(f.ws), article.GetQuery{ID: id}); err != nil {
		t.Errorf("an internal reader must still find it: %v", err)
	}
}
