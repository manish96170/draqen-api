package article

import (
	"context"
	"errors"
	"net/http"
	"testing"

	"github.com/google/uuid"

	"github.com/manish96170/draqen-api/internal/platform/apperr"
	"github.com/manish96170/draqen-api/internal/platform/reqctx"
)

func statusOf(t *testing.T, err error) int {
	t.Helper()
	if err == nil {
		return http.StatusOK
	}
	var ae *apperr.Error
	if !errors.As(err, &ae) {
		t.Fatalf("not an apperr: %v", err)
	}
	status, _ := apperr.Problem(ae, "req", "en")
	return status
}

// reads runs the three version reads and returns their statuses.
func (r *vrig) reads(t *testing.T, actor reqctx.Actor) [3]int {
	t.Helper()
	ctx := context.Background()
	_, e1 := r.svc.ListVersions(ctx, actor, VersionsQuery{ID: r.art})
	_, e2 := r.svc.GetVersion(ctx, actor, VersionQuery{ID: r.art, VersionNo: 1})
	_, e3 := r.svc.DiffVersions(ctx, actor, DiffQuery{ID: r.art, From: 1, To: 2})
	return [3]int{statusOf(t, e1), statusOf(t, e2), statusOf(t, e3)}
}

func all(code int) [3]int { return [3]int{code, code, code} }

func TestVersionReadsAuthzMatrix(t *testing.T) {
	cases := []struct {
		name  string
		atoms map[string]bool
		own   bool // the actor created the article
		want  int
	}{
		{"author on own article", map[string]bool{AtomAuthor: true, AtomReadInternal: true}, true, 200},
		{"author on another's article", map[string]bool{AtomAuthor: true, AtomReadInternal: true}, false, 404},
		{"reviewer", map[string]bool{AtomReview: true}, false, 200},
		{"publisher only", map[string]bool{AtomPublish: true, AtomReadInternal: true}, false, 403},
		{"internal reader", map[string]bool{AtomRead: true, AtomReadInternal: true}, false, 403},
		{"customer", map[string]bool{AtomRead: true}, false, 403},
		{"public (no grants)", map[string]bool{}, false, 403},
		{"deleter only", map[string]bool{AtomDelete: true}, false, 403},
	}
	for _, c := range cases {
		t.Run(c.name, func(t *testing.T) {
			r := newVRig(t, c.atoms, 3)
			actor := r.other()
			if c.own {
				actor = r.owner
			}
			if got := r.reads(t, actor); got != all(c.want) {
				t.Fatalf("list/get/diff = %v, want all %d", got, c.want)
			}
		})
	}
}

func TestVersionReadsHideMissingDeletedAndForeignArticles(t *testing.T) {
	atoms := map[string]bool{AtomReview: true}
	r := newVRig(t, atoms, 2)
	ctx, actor := context.Background(), r.other()
	missing := uuid.New()
	_, e1 := r.svc.ListVersions(ctx, actor, VersionsQuery{ID: missing})
	_, e2 := r.svc.GetVersion(ctx, actor, VersionQuery{ID: missing, VersionNo: 1})
	_, e3 := r.svc.DiffVersions(ctx, actor, DiffQuery{ID: missing, From: 1, To: 2})
	for _, e := range []error{e1, e2, e3} {
		if statusOf(t, e) != 404 {
			t.Errorf("missing article: %v", e)
		}
	}
	delete(r.st.articles, [2]uuid.UUID{r.ws, r.art})
	if got := r.reads(t, actor); got != all(404) {
		t.Errorf("deleted article = %v, want all 404", got)
	}
	other := reqctx.Actor{WorkspaceID: uuid.New(), UserID: actor.UserID, ActorID: actor.UserID}
	if got := r.reads(t, other); got != all(404) {
		t.Errorf("other workspace = %v, want all 404", got)
	}
}

func TestVersionNumbersOfAnotherArticleAre404(t *testing.T) {
	r := newVRig(t, map[string]bool{AtomReview: true}, 2)
	second := uuid.New()
	r.st.articles[[2]uuid.UUID{r.ws, second}] = liveArticle(second, nil)
	r.st.versions[[2]uuid.UUID{r.ws, second}] = []Version{{ID: uuid.New(), VersionNo: 7, Title: "x", Body: body()}}
	ctx, actor := context.Background(), r.other()
	if _, err := r.svc.GetVersion(ctx, actor, VersionQuery{ID: r.art, VersionNo: 7}); statusOf(t, err) != 404 {
		t.Errorf("get of a number of another article: %v", err)
	}
	for _, q := range []DiffQuery{{ID: r.art, From: 1, To: 7}, {ID: r.art, From: 7, To: 1}, {ID: r.art, From: 7, To: 7}, {ID: r.art, From: 1, To: 3}} {
		if _, err := r.svc.DiffVersions(ctx, actor, q); statusOf(t, err) != 404 {
			t.Errorf("diff %+v: %v", q, err)
		}
	}
}

func TestVersionReadsRejectBadNumbers(t *testing.T) {
	r := newVRig(t, map[string]bool{AtomReview: true}, 2)
	ctx, actor := context.Background(), r.other()
	for _, n := range []int{0, -1} {
		if _, err := r.svc.GetVersion(ctx, actor, VersionQuery{ID: r.art, VersionNo: n}); statusOf(t, err) != 400 {
			t.Errorf("get %d: %v", n, err)
		}
		if _, err := r.svc.DiffVersions(ctx, actor, DiffQuery{ID: r.art, From: n, To: 1}); statusOf(t, err) != 400 {
			t.Errorf("diff from %d: %v", n, err)
		}
		if _, err := r.svc.DiffVersions(ctx, actor, DiffQuery{ID: r.art, From: 1, To: n}); statusOf(t, err) != 400 {
			t.Errorf("diff to %d: %v", n, err)
		}
	}
}
