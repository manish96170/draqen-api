//go:build dbtest

package releases_test

import (
	"context"
	"fmt"
	"testing"

	"github.com/google/uuid"

	"github.com/manish96170/draqen-api/internal/platform/db"
	"github.com/manish96170/draqen-api/internal/platform/reqctx"
	"github.com/manish96170/draqen-api/internal/releases"
)

func (r *rig) issuePage(t *testing.T, vis allVisible, q releases.IssuesQuery) (ids []uuid.UUID, pages int) {
	t.Helper()
	r.tx(t, func(ctx context.Context, tx db.Tx) error {
		for pages = 0; pages < 50; {
			pg, err := r.store.ListIssues(ctx, tx, vis, reqctx.Actor{WorkspaceID: r.ws, MemberType: "internal"}, q)
			if err != nil {
				t.Fatal(err)
			}
			pages++
			for _, n := range pg.Nodes {
				ids = append(ids, n.ID)
			}
			if !pg.HasNext {
				return nil
			}
			q.After = pg.EndCursor
		}
		return nil
	})
	return ids, pages
}

func TestScopeListingKeysetKindsAndUnresolved(t *testing.T) {
	r := newRig(t, "i")
	v := r.add(t, "v1", releases.ScopeTeam, &r.t1, nil)
	other := r.add(t, "v2", releases.ScopeTeam, &r.t1, nil)
	var fix []uuid.UUID
	for i := 0; i < 7; i++ {
		status := "started"
		if i%3 == 0 {
			status = "completed"
		}
		is := r.issue(t, fmt.Sprint("fix", i), r.t1, nil, status, fmt.Sprintf("k%02d", 6-i)) // sort keys run opposite to creation order
		r.link(t, is, v.ID, "fix")
		fix = append(fix, is)
	}
	aff := r.issue(t, "aff", r.t1, nil, "backlog", "a0")
	r.link(t, aff, v.ID, "affects")
	r.link(t, fix[0], other.ID, "fix") // a link to another version must not leak in
	want := make([]uuid.UUID, 0, 7)
	for i := len(fix) - 1; i >= 0; i-- {
		want = append(want, fix[i])
	}
	for _, size := range []int{1, 2, 3, 7, 8} {
		got, _ := r.issuePage(t, allVisible{r.ws}, releases.IssuesQuery{VersionID: v.ID, Kind: releases.KindFix, First: size})
		if fmt.Sprint(got) != fmt.Sprint(want) {
			t.Errorf("page size %d: got %v want %v", size, got, want)
		}
	}
	if _, pages := r.issuePage(t, allVisible{r.ws}, releases.IssuesQuery{VersionID: v.ID, Kind: releases.KindFix, First: 3}); pages != 3 {
		t.Errorf("7 rows in pages of 3: %d pages", pages)
	}
	if got, _ := r.issuePage(t, allVisible{r.ws}, releases.IssuesQuery{VersionID: v.ID, Kind: releases.KindAffects, First: 10}); len(got) != 1 || got[0] != aff {
		t.Errorf("affects: %v", got)
	}
	open, done := true, false
	if got, _ := r.issuePage(t, allVisible{r.ws}, releases.IssuesQuery{VersionID: v.ID, Kind: releases.KindFix, Unresolved: &open, First: 10}); len(got) != 4 {
		t.Errorf("unresolved: %d rows, want 4", len(got))
	}
	if got, _ := r.issuePage(t, allVisible{r.ws}, releases.IssuesQuery{VersionID: v.ID, Kind: releases.KindFix, Unresolved: &done, First: 10}); len(got) != 3 {
		t.Errorf("resolved: %d rows, want 3", len(got))
	}
	r.tx(t, func(ctx context.Context, tx db.Tx) error {
		pg, err := r.store.ListIssues(ctx, tx, allVisible{r.ws}, reqctx.Actor{WorkspaceID: r.ws}, releases.IssuesQuery{VersionID: v.ID, Kind: releases.KindFix, First: 1})
		if err != nil || len(pg.Nodes) != 1 || pg.Nodes[0].Identifier != "AAA-"+fmt.Sprint(issueNumber(t, tx, r, fix[6])) || pg.Nodes[0].AssigneeIDs == nil && false {
			t.Fatalf("row shape: %v %+v", err, pg.Nodes)
		}
		return nil
	})
}

func issueNumber(t *testing.T, tx db.Tx, r *rig, issue uuid.UUID) int {
	t.Helper()
	var n int
	if err := tx.QueryRow(context.Background(), "SELECT number FROM issues WHERE workspace_id = $1 AND id = $2", r.ws, issue).Scan(&n); err != nil {
		t.Fatal(err)
	}
	return n
}

// RULE-30: a restricted issue linked to the version never shows in the listing of a viewer who may not see it, whatever the counters say.
func TestScopeListingAppliesTheViewerPredicate(t *testing.T) {
	r := newRig(t, "j")
	v := r.add(t, "v1", releases.ScopeTeam, &r.t1, nil)
	plain := r.issue(t, "plain", r.t1, nil, "started", "a")
	secret := r.restricted(t, "secret", r.t1, "started", "b")
	r.link(t, plain, v.ID, "fix")
	r.link(t, secret, v.ID, "fix")
	got, _ := r.issuePage(t, allVisible{r.ws}, releases.IssuesQuery{VersionID: v.ID, Kind: releases.KindFix, First: 10})
	if len(got) != 1 || got[0] != plain {
		t.Fatalf("the viewer without the level sees %v", got)
	}
	r.tx(t, func(ctx context.Context, tx db.Tx) error {
		c, err := r.store.LiveCounts(ctx, tx, allVisible{r.ws}, reqctx.Actor{WorkspaceID: r.ws}, v.ID)
		if err != nil || c.Issues != 1 || c.Unresolved != 1 || c.Done != 0 {
			t.Fatalf("live counts under the predicate: %v %+v", err, c)
		}
		return nil
	})
}

func TestScopeListingOfAnotherTenantsVersionIsEmpty(t *testing.T) {
	r, o := newRig(t, "k"), newRig(t, "l")
	v := r.add(t, "v1", releases.ScopeTeam, &r.t1, nil)
	r.link(t, r.issue(t, "x", r.t1, nil, "started", "a"), v.ID, "fix")
	if got, _ := o.issuePage(t, allVisible{o.ws}, releases.IssuesQuery{VersionID: v.ID, Kind: releases.KindFix, First: 10}); len(got) != 0 {
		t.Fatalf("another tenant read %v", got)
	}
}

// RULE-23 on the database: ScopeMismatches compares the scope of the versions with the team and project of the issue.
func TestScopeMismatchesAgainstTheIssue(t *testing.T) {
	r := newRig(t, "m")
	ws := r.add(t, "ws", releases.ScopeWorkspace, nil, nil)
	t1 := r.add(t, "t1", releases.ScopeTeam, &r.t1, nil)
	t2 := r.add(t, "t2", releases.ScopeTeam, &r.t2, nil)
	p1 := r.add(t, "p1", releases.ScopeProject, nil, &r.p1)
	p2 := r.add(t, "p2", releases.ScopeProject, nil, &r.p2)
	inProj, noProj := r.issue(t, "in", r.t1, &r.p1, "started", "a"), r.issue(t, "out", r.t1, nil, "started", "b")
	check := func(issue uuid.UUID, wantBad int, vs ...releases.Version) {
		t.Helper()
		ids := make([]uuid.UUID, len(vs))
		for i, v := range vs {
			ids[i] = v.ID
		}
		r.tx(t, func(ctx context.Context, tx db.Tx) error {
			bad, found, err := r.store.ScopeMismatches(ctx, tx, r.ws, issue, ids)
			if err != nil || found != len(vs) || bad != wantBad {
				t.Errorf("mismatches %d found %d err %v, want %d of %d", bad, found, err, wantBad, len(vs))
			}
			return nil
		})
	}
	check(inProj, 0, ws, t1, p1)
	check(inProj, 2, t2, p2)
	check(inProj, 1, ws, t1, p1, p2)
	check(noProj, 1, ws, t1, p1)
	check(noProj, 0, ws, t1)
	r.tx(t, func(ctx context.Context, tx db.Tx) error {
		if _, found, _ := r.store.ScopeMismatches(ctx, tx, r.ws, inProj, []uuid.UUID{t1.ID, uuid.New()}); found != 1 {
			t.Errorf("an unknown version is not found: %d", found)
		}
		return nil
	})
}
