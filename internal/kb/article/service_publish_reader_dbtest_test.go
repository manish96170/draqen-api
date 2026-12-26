//go:build dbtest

package article_test

import (
	"testing"

	"github.com/manish96170/draqen-api/internal/kb"
	"github.com/manish96170/draqen-api/internal/kb/article"
	"github.com/manish96170/draqen-api/internal/platform/reqctx"
)

// Per reader kind: an internal reader, a customer, a guest and the list see a published article and see nothing after unpublish, archive or
// delete (the audience predicate of KB-04 decides, the writers do not widen anything).
func TestEveryReaderKindFollowsPublishAndUnpublish(t *testing.T) {
	ws := uid("rd-kinds")
	r := newRig(t, ws)
	c := r.cat(t, ws, "Pub", kb.AudiencePublic, nil)
	readers := map[string]reqctx.Actor{"internal": internal(ws), "customer": customer(ws, 1), "customer no tier": customer(ws, 2), "guest": guest(ws)}
	for _, end := range []string{"unpublish", "archive", "delete"} {
		a := r.ready(t, ws, "Doc "+end, kb.AudiencePublic, &c)
		for name, who := range readers {
			if _, err := r.svc.Get(r.ctx, who, article.GetQuery{ID: a.ID}); code(err) != "not_found" {
				t.Fatalf("%s sees a draft: %v", name, err)
			}
		}
		p := r.pub(t, ws, a)
		for name, who := range readers {
			if _, err := r.svc.Get(r.ctx, who, article.GetQuery{ID: a.ID}); err != nil {
				t.Fatalf("%s %s: cannot read the published article: %v", end, name, err)
			}
		}
		switch end {
		case "unpublish":
			_, _ = r.svc.Unpublish(r.ctx, internal(ws), article.TransitionInput{ID: a.ID, ExpectedVersion: p.Version})
		case "archive":
			_, _ = r.svc.Archive(r.ctx, internal(ws), article.TransitionInput{ID: a.ID, ExpectedVersion: p.Version})
		case "delete":
			_ = r.svc.Delete(r.ctx, internal(ws), article.DeleteInput{ID: a.ID, ExpectedVersion: p.Version})
		}
		for name, who := range readers {
			if _, err := r.svc.Get(r.ctx, who, article.GetQuery{ID: a.ID}); code(err) != "not_found" {
				t.Fatalf("after %s %s still reads it: %v", end, name, err)
			}
		}
	}
}
