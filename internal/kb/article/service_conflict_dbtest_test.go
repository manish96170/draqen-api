//go:build dbtest

package article_test

import (
	"testing"

	"github.com/manish96170/draqen-api/internal/kb"
	"github.com/manish96170/draqen-api/internal/kb/article"
	"github.com/manish96170/draqen-api/internal/platform/authz"
)

// R3-P2-3: the 409 carries the article exactly when Get would return it: both paths use the same permission function and scope. Table of actor
// and article combinations with the real authorizer.
func TestStaleConflictBodyMatchesWhatGetReturns(t *testing.T) {
	ps := personas()
	ps["authordel"] = append(append([]authz.Cell{}, cellsAuthor...), cellsDeleter...)
	ps["readerdel"] = append(append([]authz.Cell{}, cellsReader...), cellsDeleter...)
	r, ws := realRig(t, "conflictget", ps)
	cat, _ := r.cats.Create(r.ctx, as(ws, "catmgr"), catInput("Open", kb.AudiencePublic))
	own, _ := r.svc.Create(r.ctx, as(ws, "authordel"), article.CreateInput{Title: "Own", Audience: kb.AudiencePublic, CategoryID: &cat.ID})
	other, _ := r.svc.Create(r.ctx, as(ws, "author1"), article.CreateInput{Title: "Other", Audience: kb.AudiencePublic, CategoryID: &cat.ID})
	r.publish(t, ws, own.ID)
	r.publish(t, ws, other.ID)
	for _, tc := range []struct{ who, art string }{{"authordel", "own"}, {"authordel", "other"}, {"readerdel", "own"}, {"readerdel", "other"}, {"del", "own"}, {"del", "other"}} {
		a := own
		if tc.art == "other" {
			a = other
		}
		_, gerr := r.svc.Get(r.ctx, as(ws, tc.who), article.GetQuery{ID: a.ID})
		ae := asAppErr(r.svc.Delete(r.ctx, as(ws, tc.who), article.DeleteInput{ID: a.ID, ExpectedVersion: 9}))
		if ae == nil || ae.Code != "conflict" {
			t.Fatalf("%s/%s: %v", tc.who, tc.art, ae)
		}
		if got, want := ae.Extensions["current"] != nil, gerr == nil; got != want {
			t.Errorf("%s on the %s article: the 409 carries the article=%v but Get returns it=%v (%v)", tc.who, tc.art, got, want, gerr)
		}
	}
}
