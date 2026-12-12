//go:build dbtest

package releases_test

import (
	"context"
	"errors"
	"fmt"
	"testing"
	"time"

	"github.com/manish96170/draqen-api/internal/platform/db"
	"github.com/manish96170/draqen-api/internal/releases"
)

func collect(t *testing.T, r *rig, q releases.ListQuery, pageSize int) (names []string, pages int) {
	t.Helper()
	q.First = pageSize
	r.tx(t, func(ctx context.Context, tx db.Tx) error {
		for pages = 0; pages < 50; {
			pg, err := r.store.List(ctx, tx, r.ws, q)
			if err != nil {
				t.Fatal(err)
			}
			pages++
			for _, v := range pg.Nodes {
				names = append(names, v.Name)
			}
			if !pg.HasNext {
				return nil
			}
			q.After = pg.EndCursor
		}
		return nil
	})
	return names, pages
}

// Keyset listing walks every row once, in (sort_key, id) order, whatever the page size (acceptance: keyset scope listing).
func TestKeysetListingWalksEveryVersionOnce(t *testing.T) {
	r := newRig(t, "d")
	var want []string
	for i := 0; i < 11; i++ {
		n := fmt.Sprintf("v%02d", i)
		r.add(t, n, releases.ScopeTeam, &r.t1, nil)
		want = append(want, n)
	}
	r.add(t, "other-team", releases.ScopeTeam, &r.t2, nil)
	for _, size := range []int{1, 3, 5, 11, 12, 250} {
		got, _ := collect(t, r, releases.ListQuery{TeamID: &r.t1}, size)
		if fmt.Sprint(got) != fmt.Sprint(want) {
			t.Errorf("page size %d: %v", size, got)
		}
	}
	if _, pages := collect(t, r, releases.ListQuery{TeamID: &r.t1}, 5); pages != 3 {
		t.Errorf("11 rows in pages of 5: %d pages", pages)
	}
	if got, _ := collect(t, r, releases.ListQuery{}, 4); len(got) != 12 {
		t.Errorf("unfiltered: %d rows", len(got))
	}
}

func TestListFiltersStateArchivedNameAndBadInput(t *testing.T) {
	r := newRig(t, "e")
	a := r.add(t, "Alpha", releases.ScopeTeam, &r.t1, nil)
	r.add(t, "Beta", releases.ScopeTeam, &r.t1, nil)
	r.add(t, "Gamma", releases.ScopeProject, nil, &r.p1)
	r.tx(t, func(ctx context.Context, tx db.Tx) error {
		st := releases.StateArchived
		now := a.CreatedAt
		_, err := r.store.Update(ctx, tx, r.ws, a.ID, 1, releases.Change{State: &st, ArchivedAt: releases.Opt[time.Time]{Set: true, Val: &now}})
		return err
	})
	names := func(q releases.ListQuery) string { g, _ := collect(t, r, q, 10); return fmt.Sprint(g) }
	if got := names(releases.ListQuery{}); got != "[Beta Gamma]" {
		t.Errorf("archived hidden by default: %s", got)
	}
	if got := names(releases.ListQuery{IncludeArchived: true}); got != "[Alpha Beta Gamma]" {
		t.Errorf("include_archived: %s", got)
	}
	if got := names(releases.ListQuery{States: []releases.State{releases.StateArchived}}); got != "[Alpha]" {
		t.Errorf("state=archived names the archived rows without the flag: %s", got)
	}
	if got := names(releases.ListQuery{States: []releases.State{releases.StatePlanned}}); got != "[Beta Gamma]" {
		t.Errorf("state=planned: %s", got)
	}
	if got := names(releases.ListQuery{ProjectID: &r.p1}); got != "[Gamma]" {
		t.Errorf("project filter: %s", got)
	}
	if got := names(releases.ListQuery{Q: "ET"}); got != "[Beta]" {
		t.Errorf("q is a case-insensitive substring of the name: %s", got)
	}
	if got := names(releases.ListQuery{Q: "100%"}); got != "[]" {
		t.Errorf("q has no wildcard meaning: %s", got)
	}
	r.tx(t, func(ctx context.Context, tx db.Tx) error {
		for name, q := range map[string]releases.ListQuery{"bad page size": {First: 251}, "bad state": {States: []releases.State{"x"}}} {
			if _, err := r.store.List(ctx, tx, r.ws, q); !errors.Is(err, releases.ErrBadQuery) {
				t.Errorf("%s: %v", name, err)
			}
		}
		if _, err := r.store.List(ctx, tx, r.ws, releases.ListQuery{After: "garbage"}); !errors.Is(err, releases.ErrBadCursor) {
			t.Errorf("bad cursor: %v", err)
		}
		return nil
	})
}
