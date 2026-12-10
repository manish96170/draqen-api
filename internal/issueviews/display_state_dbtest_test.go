//go:build dbtest

package issueviews_test

import (
	"context"
	"errors"
	"sync"
	"testing"

	"github.com/google/uuid"

	"github.com/manish96170/draqen-api/internal/issueviews"
	"github.com/manish96170/draqen-api/internal/platform/db"
)

func ptr(n int) *int { return &n }

func TestStoreCreateReplaceAndConcurrency(t *testing.T) {
	w := newWorld(t)
	k := w.key(w.u1, w.shared)
	if st := w.get(t, k); st.Version != 0 || string(st.Display) != "{}" || st.SavedViewID != w.shared {
		t.Fatalf("empty = %+v", st)
	}
	st, err := w.put(t, k, `{"layout":"board","board":{"column_by":"status"}}`, ptr(0))
	if err != nil || st.Version != 1 || len(st.CollapsedGroups) != 1 {
		t.Fatalf("create = %+v %v", st, err)
	}
	if _, err := w.put(t, k, `{}`, ptr(0)); !errors.Is(err, issueviews.ErrVersionConflict) {
		t.Fatalf("create over existing: %v", err)
	}
	if _, err := w.put(t, k, `{}`, ptr(5)); !errors.Is(err, issueviews.ErrVersionConflict) {
		t.Fatalf("stale: %v", err)
	}
	var ce *issueviews.ConflictError
	_, err = w.put(t, k, `{}`, ptr(5))
	if !errors.As(err, &ce) || ce.Current.Version != 1 {
		t.Fatalf("conflict carries current: %v", err)
	}
	if st, err = w.put(t, k, `{"density":"compact"}`, ptr(1)); err != nil || st.Version != 2 || string(st.Display) != `{"density": "compact"}` {
		t.Fatalf("update = %+v %v", st, err)
	}
	if st, err = w.put(t, k, `{}`, nil); err != nil || st.Version != 3 {
		t.Fatalf("unconditional replace = %+v %v", st, err)
	}
	if _, err := w.put(t, w.key(w.u1, w.shared), `{}`, ptr(3)); err != nil {
		t.Fatal(err)
	}
}

func TestStoreConcurrentWritersExactlyOneWins(t *testing.T) {
	w := newWorld(t)
	k := w.key(w.u1, w.shared)
	if _, err := w.put(t, k, `{}`, ptr(0)); err != nil {
		t.Fatal(err)
	}
	var wg sync.WaitGroup
	var mu sync.Mutex
	wins, conflicts := 0, 0
	for i := 0; i < 8; i++ {
		wg.Add(1)
		go func() {
			defer wg.Done()
			_, err := w.put(t, k, `{"density":"compact"}`, ptr(1))
			mu.Lock()
			defer mu.Unlock()
			switch {
			case err == nil:
				wins++
			case errors.Is(err, issueviews.ErrVersionConflict):
				conflicts++
			default:
				t.Error(err)
			}
		}()
	}
	wg.Wait()
	if wins != 1 || conflicts != 7 || w.get(t, k).Version != 2 {
		t.Fatalf("wins %d conflicts %d version %d", wins, conflicts, w.get(t, k).Version)
	}
}

func TestStoreOwnRowOnly(t *testing.T) {
	w := newWorld(t)
	if _, err := w.put(t, w.key(w.u1, w.shared), `{"layout":"table"}`, nil); err != nil {
		t.Fatal(err)
	}
	if st := w.get(t, w.key(w.u2, w.shared)); st.Version != 0 {
		t.Fatalf("u2 reads u1's row: %+v", st)
	}
	if _, err := w.put(t, w.key(w.u2, w.shared), `{"layout":"list"}`, ptr(1)); !errors.Is(err, issueviews.ErrVersionConflict) {
		t.Fatalf("u2 updates u1's row: %v", err)
	}
	w.tx(t, w.ws, func(ctx context.Context, q db.Querier) error { return w.store.Reset(ctx, q, w.key(w.u2, w.shared)) })
	if st := w.get(t, w.key(w.u1, w.shared)); st.Version != 1 || string(st.Display) != `{"layout": "table"}` {
		t.Fatalf("u2's delete changed u1's row: %+v", st)
	}
	w.tx(t, w.ws, func(ctx context.Context, q db.Querier) error { return w.store.Reset(ctx, q, w.key(w.u1, w.shared)) })
	if st := w.get(t, w.key(w.u1, w.shared)); st.Version != 0 {
		t.Fatalf("delete left %+v", st)
	}
}

func TestStoreViewVisibility(t *testing.T) {
	w := newWorld(t)
	team := func(user, view uuid.UUID) error {
		var err error
		w.tx(t, w.ws, func(ctx context.Context, q db.Querier) error {
			_, err = w.store.ViewTeam(ctx, q, w.key(user, view))
			return nil
		})
		return err
	}
	if err := team(w.u1, w.shared); err != nil {
		t.Fatalf("workspace view: %v", err)
	}
	if err := team(w.u1, w.priv); err != nil {
		t.Fatalf("owner of personal view: %v", err)
	}
	for name, v := range map[string]uuid.UUID{"other's personal view": w.priv, "deleted view": w.deleted, "unknown view": uuid.New()} {
		user := w.u2
		if name != "other's personal view" {
			user = w.u1
		}
		if err := team(user, v); !errors.Is(err, issueviews.ErrViewNotFound) {
			t.Errorf("%s: %v", name, err)
		}
	}
}

func TestStoreWorkspaceIsolation(t *testing.T) {
	w := newWorld(t)
	if _, err := w.put(t, w.key(w.u1, w.shared), `{"layout":"table"}`, nil); err != nil {
		t.Fatal(err)
	}
	// Workspace B's transaction cannot see, change or delete workspace A's row, even naming A's ids.
	cross := issueviews.Key{Workspace: w.otherWS, User: w.u1, View: w.shared}
	if st := w.get(t, cross); st.Version != 0 {
		t.Fatalf("cross-workspace read: %+v", st)
	}
	var err error
	w.tx(t, w.otherWS, func(ctx context.Context, q db.Querier) error { _, err = w.store.ViewTeam(ctx, q, cross); return nil })
	if !errors.Is(err, issueviews.ErrViewNotFound) {
		t.Fatalf("cross-workspace view: %v", err)
	}
	spoof := issueviews.Key{Workspace: w.ws, User: w.u1, View: w.shared}
	w.tx(t, w.otherWS, func(ctx context.Context, q db.Querier) error { return w.store.Reset(ctx, q, spoof) })
	if st := w.get(t, spoof); st.Version != 1 {
		t.Fatalf("workspace B deleted workspace A's row: %+v", st)
	}
	_, perr := w.put(t, issueviews.Key{Workspace: w.otherWS, User: w.u1, View: w.shared}, `{}`, nil)
	if perr == nil {
		t.Fatal("insert for another workspace's view and user succeeded")
	}
}
