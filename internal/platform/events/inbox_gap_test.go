package events

import (
	"testing"
	"time"

	"github.com/google/uuid"
)

// An open gap keeps its lower bound: an event of a later batch that names no predecessor is held behind the gap, it does not move the tip, so every
// retry still starts at the last contiguous event.
func TestWatchGapKeepsItsLowerBoundAgainstAnEventWithoutPrev(t *testing.T) {
	var w watch
	ws, ids := uuid.New(), map[int]uuid.UUID{}
	obs1(&w, t0, ws, ids, 1, 0)
	obs1(&w, t0, ws, ids, 3, 2) // 2 is missing
	if _, ok, _ := obs1(&w, t0, ws, ids, 4, 0); ok {
		t.Fatal("inside the back-off")
	}
	s, ok, _ := obs1(&w, t0.Add(10*time.Second), ws, ids, 4, 0)
	if !ok || s.From.SyncID != 1 || s.To.SyncID != 4 {
		t.Fatalf("the retry must still start at 1: %+v %v", s, ok)
	}
	w.learn("q", ws, "", ids[2])
	st := w.st[watchKey{"q", "", ws}]
	if st.tip.SyncID != 4 || len(st.ahead) != 0 || len(st.learned) != 0 {
		t.Fatalf("closing the gap takes 3 and then 4: %+v", st)
	}
}

func TestWatchLearnedIsBounded(t *testing.T) {
	var w watch
	ws, ids := uuid.New(), map[int]uuid.UUID{}
	obs1(&w, t0, ws, ids, 1, 0)
	obs1(&w, t0, ws, ids, 3, 2)
	for i := 0; i < 1100; i++ {
		w.learn("q", ws, "", uuid.New()) // nothing is waiting for these
	}
	if n := len(w.st[watchKey{"q", "", ws}].learned); n != 0 {
		t.Fatalf("%d learned ids retained", n)
	}
	// ids that are wanted are consumed by the absorb that they cause
	var c watch
	obs1(&c, t0, ws, ids, 1, 0)
	prevs := make([]uuid.UUID, 0, 900)
	for i := 0; i < 900; i++ {
		p := uuid.New()
		prevs = append(prevs, p)
		c.observe(t0, "q", ws, uuid.New(), PosHint{Position: Position{SyncID: int64(10 + i)}, Prev: &PrevHint{Position: Position{SyncID: 5}, EventID: p}})
	}
	for _, p := range prevs {
		c.learn("q", ws, "", p)
	}
	if n := len(c.st[watchKey{"q", "", ws}].learned); n > aheadCap {
		t.Fatalf("%d learned ids retained", n)
	}
	if n := len(c.st[watchKey{"q", "", ws}].ahead); n != 0 {
		t.Fatalf("%d events still held", n)
	}
}
