package events

import (
	"testing"
	"time"

	"github.com/google/uuid"
)

// 1, 3, 5 and 7 are delivered: gaps at 2, 4 and 6.
func prefixStream(t *testing.T) (*watch, uuid.UUID, map[int]uuid.UUID) {
	t.Helper()
	var w watch
	ws, ids := uuid.New(), map[int]uuid.UUID{}
	obs1(&w, t0, ws, ids, 1, 0)
	for n := 3; n <= 7; n += 2 {
		obs1(&w, t0, ws, ids, n, n-1)
	}
	return &w, ws, ids
}

func tipOf(w *watch, ws uuid.UUID, group string) (int64, int) {
	s := w.st[watchKey{"q", group, ws}]
	return s.tip.SyncID, len(s.ahead)
}

// The tip is the lower bound of the earliest open gap and moves only over a chain that is contiguous from it: recovering 4 and 6 (whose successors 5 and 7
// are held) does not move it while 2 is missing; recovering 2 then takes 3, 4, 5, 6 and 7 in one go.
func TestWatchTipAdvancesOnlyOverAContiguousPrefix(t *testing.T) {
	for name, order := range map[string][]int{"ascending": {4, 6, 2}, "descending": {6, 4, 2}, "earliest first": {2, 4, 6}} {
		t.Run(name, func(t *testing.T) {
			w, ws, ids := prefixStream(t)
			two := false
			for _, n := range order {
				w.learn("q", ws, "", ids[n])
				two = two || n == 2
				if tip, held := tipOf(w, ws, ""); !two && (tip != 1 || held != 3) {
					t.Fatalf("with 2 missing the tip is %d and %d are held: it must stay at 1 and 3", tip, held)
				}
			}
			if tip, held := tipOf(w, ws, ""); tip != 7 || held != 0 {
				t.Fatalf("tip %d, held %d", tip, held)
			}
		})
	}
	w, ws, ids := prefixStream(t)
	w.learn("q", ws, "", ids[4])
	w.learn("q", ws, "", ids[6])
	s, ok, _ := obs1(w, t0.Add(10*time.Second), ws, ids, 7, 6) // a duplicate of a held event: the retry
	if !ok || s.From.SyncID != 1 || s.To.SyncID != 7 {
		t.Fatalf("the retry must start at the earliest open gap: %+v %v", s, ok)
	}
	if _, ok, _ := obs1(w, t0.Add(10*time.Second), ws, ids, 1, 0); ok {
		t.Fatal("a duplicate of the tip event raises nothing")
	}
	if tip, held := tipOf(w, ws, ""); tip != 1 || held != 3 {
		t.Fatalf("duplicates must not move anything: %d %d", tip, held)
	}
}

// A learned event that is itself behind the gap proves nothing, and groups are independent streams.
func TestWatchGroupsAreIndependentAndLearnedHeldEventsProveNothing(t *testing.T) {
	var w watch
	ws, ids := uuid.New(), map[int]uuid.UUID{}
	feed := func(group string, n, prev int) {
		id, h := ev(ids, n, prev)
		h.Group = group
		w.observe(t0, "q", ws, id, h)
	}
	feed("a", 1, 0)
	feed("b", 2, 0)
	feed("a", 4, 3) // a: 3 missing
	feed("b", 3, 2)
	feed("b", 5, 4) // b: 4 missing is not the same event as a's 3
	w.learn("q", ws, "a", ids[4])
	if tip, held := tipOf(&w, ws, "a"); tip != 1 || held != 1 {
		t.Fatalf("a held event is not a missing predecessor: %d %d", tip, held)
	}
	w.learn("q", ws, "a", ids[3])
	if tip, held := tipOf(&w, ws, "a"); tip != 4 || held != 0 {
		t.Fatalf("a: %d %d", tip, held)
	}
	if tip, held := tipOf(&w, ws, "b"); tip != 3 || held != 1 {
		t.Fatalf("group b must be untouched: %d %d", tip, held)
	}
}
