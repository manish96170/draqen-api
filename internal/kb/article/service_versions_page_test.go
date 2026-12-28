package article

import (
	"context"
	"testing"

	"github.com/google/uuid"

	"github.com/manish96170/draqen-api/internal/platform/reqctx"
)

func nos(p VersionPage) (out []int) {
	for _, v := range p.Nodes {
		out = append(out, v.VersionNo)
	}
	return out
}

func TestListVersionsKeysetNewestFirst(t *testing.T) {
	r := newVRig(t, map[string]bool{AtomReview: true}, 5)
	ctx, actor := context.Background(), r.other()
	var seen []int
	after := ""
	for pages := 0; pages < 5; pages++ {
		p, err := r.svc.ListVersions(ctx, actor, VersionsQuery{ID: r.art, First: 2, After: after})
		if err != nil {
			t.Fatal(err)
		}
		for _, v := range p.Nodes {
			if v.Body != nil {
				t.Fatal("a list row carries no body")
			}
		}
		seen = append(seen, nos(p)...)
		if !p.HasNext {
			break
		}
		after = p.EndCursor
	}
	if want := []int{5, 4, 3, 2, 1}; len(seen) != 5 || seen[0] != want[0] || seen[4] != want[4] {
		t.Fatalf("seen %v, want %v", seen, want)
	}
	for i := 1; i < len(seen); i++ {
		if seen[i] >= seen[i-1] {
			t.Fatalf("not descending: %v", seen)
		}
	}
}

func TestListVersionsPageBounds(t *testing.T) {
	r := newVRig(t, map[string]bool{AtomReview: true}, 3)
	ctx, actor := context.Background(), r.other()
	for _, n := range []int{-1, VersionsMaxPage + 1} {
		if _, err := r.svc.ListVersions(ctx, actor, VersionsQuery{ID: r.art, First: n}); statusOf(t, err) != 400 {
			t.Errorf("first %d: %v", n, err)
		}
	}
	p, err := r.svc.ListVersions(ctx, actor, VersionsQuery{ID: r.art})
	if err != nil || len(p.Nodes) != 3 || p.HasNext {
		t.Fatalf("default page: %v %v", nos(p), err)
	}
	p, err = r.svc.ListVersions(ctx, actor, VersionsQuery{ID: r.art, First: VersionsMaxPage})
	if err != nil || len(p.Nodes) != 3 {
		t.Fatalf("max page: %v %v", nos(p), err)
	}
}

func TestListVersionsCursorIsBound(t *testing.T) {
	r := newVRig(t, map[string]bool{AtomReview: true}, 4)
	ctx, actor := context.Background(), r.other()
	p, err := r.svc.ListVersions(ctx, actor, VersionsQuery{ID: r.art, First: 1})
	if err != nil || p.EndCursor == "" {
		t.Fatal(err)
	}
	second := r.other()
	for name, c := range map[string]struct {
		a   reqctx.Actor
		tok string
	}{"another actor": {second, p.EndCursor}, "garbage": {actor, "x"}} {
		if _, err := r.svc.ListVersions(ctx, c.a, VersionsQuery{ID: r.art, After: c.tok}); statusOf(t, err) != 400 {
			t.Errorf("%s: %v", name, err)
		}
	}
	art2 := uuid.New()
	r.st.articles[[2]uuid.UUID{r.ws, art2}] = liveArticle(art2, nil)
	if _, err := r.svc.ListVersions(ctx, actor, VersionsQuery{ID: art2, After: p.EndCursor}); statusOf(t, err) != 400 {
		t.Errorf("cursor of another article: %v", err)
	}
}
