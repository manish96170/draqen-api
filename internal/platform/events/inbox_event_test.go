package events

import (
	"context"
	"testing"
	"time"

	"github.com/google/uuid"
)

var t0 = time.Date(2026, 12, 6, 10, 0, 0, 0, time.UTC)

// ev builds the hint of event n whose predecessor in the stream is event prev (0: none); ids[n] is its event id.
func ev(ids map[int]uuid.UUID, n, prev int) (uuid.UUID, PosHint) {
	if ids[n] == uuid.Nil {
		ids[n] = uuid.New()
	}
	h := PosHint{Position: Position{SyncID: int64(n), Micros: int64(n)}}
	if prev > 0 {
		if ids[prev] == uuid.Nil {
			ids[prev] = uuid.New()
		}
		h.Prev = &PrevHint{Position: Position{SyncID: int64(prev), Micros: int64(prev)}, EventID: ids[prev]}
	}
	return ids[n], h
}

func TestPositionOrder(t *testing.T) {
	a, b := Position{1, 0, 5}, Position{1, 1, 0}
	if !a.Less(b) || b.Less(a) || a.Less(a) || !(Position{0, 9, 9}).Less(Position{1, 0, 0}) {
		t.Fatal("positions order by sync id, seq, micros")
	}
}

func obs1(w *watch, now time.Time, ws uuid.UUID, ids map[int]uuid.UUID, n, prev int) (CatchUpSignal, bool, bool) {
	id, h := ev(ids, n, prev)
	return w.observe(now, "q", ws, id, h)
}

func TestWatchFirstSightAndInOrderRaiseNothing(t *testing.T) {
	var w watch
	ws, ids := uuid.New(), map[int]uuid.UUID{}
	for n := 1; n <= 4; n++ {
		if _, ok, lost := obs1(&w, t0, ws, ids, n+2, n+1); ok || lost {
			t.Fatalf("event %d: in order is silent", n)
		}
	}
}

// The gap stays open while the missing event is missing: the tip does not move past it, later deliveries signal again after the back-off, and the
// signal stops once the event arrives from the transport or from a catch-up.
func TestWatchKeepsAGapOpenUntilTheMissingEventArrives(t *testing.T) {
	var w watch
	ws, ids := uuid.New(), map[int]uuid.UUID{}
	obs1(&w, t0, ws, ids, 1, 0)
	s, ok, _ := obs1(&w, t0, ws, ids, 3, 2) // 2 is missing
	if !ok || s.Reason != ReasonGap || s.From.SyncID != 1 || s.To.SyncID != 3 {
		t.Fatalf("%+v %v", s, ok)
	}
	if _, ok, _ := obs1(&w, t0.Add(time.Second), ws, ids, 4, 3); ok {
		t.Fatal("inside the back-off the open gap is not signalled again")
	}
	s, ok, _ = obs1(&w, t0.Add(3*time.Second), ws, ids, 5, 4)
	if !ok || s.Reason != ReasonGap || s.From.SyncID != 1 || s.To.SyncID != 5 {
		t.Fatalf("a later delivery signals the still open gap: %+v %v", s, ok)
	}
	w.learn("q", ws, "", ids[2]) // the catch-up delivered 2
	if _, ok, _ := obs1(&w, t0.Add(time.Hour), ws, ids, 6, 5); ok {
		t.Fatal("the gap is closed")
	}
	if w.st[watchKey{"q", "", ws}].tip.SyncID != 6 {
		t.Fatal("the tip must move over the absorbed events")
	}
}

func TestWatchClosesAGapWhenTheMissingEventArrivesInTheTransport(t *testing.T) {
	var w watch
	ws, ids := uuid.New(), map[int]uuid.UUID{}
	obs1(&w, t0, ws, ids, 1, 0)
	obs1(&w, t0, ws, ids, 3, 2)
	if _, ok, _ := obs1(&w, t0.Add(time.Hour), ws, ids, 2, 1); ok {
		t.Fatal("the late predecessor closes the gap and is not itself a reorder")
	}
	if _, ok, _ := obs1(&w, t0.Add(2*time.Hour), ws, ids, 4, 3); ok {
		t.Fatal("closed")
	}
}

func TestWatchGivesUpAfterTheRetriesAndSaysSoOnce(t *testing.T) {
	var w watch
	ws, ids := uuid.New(), map[int]uuid.UUID{}
	obs1(&w, t0, ws, ids, 1, 0)
	signals, lost := 0, 0
	for i := 0; i < 20; i++ {
		n := i + 3
		_, ok, l := obs1(&w, t0.Add(time.Duration(i)*time.Hour), ws, ids, n, n-1)
		if ok {
			signals++
		}
		if l {
			lost++
		}
	}
	if signals != gapRetries || lost != 1 {
		t.Fatalf("%d signals, %d unresolved", signals, lost)
	}
}

func TestWatchReorderGroupsAndBounds(t *testing.T) {
	var w watch
	ws, ids := uuid.New(), map[int]uuid.UUID{}
	obs1(&w, t0, ws, ids, 3, 0)
	s, ok, _ := obs1(&w, t0, ws, ids, 2, 1)
	if !ok || s.Reason != ReasonReorder || s.From.SyncID != 2 || s.To.SyncID != 3 {
		t.Fatalf("%+v %v", s, ok)
	}
	if _, ok, _ := w.observe(t0, "q", uuid.New(), uuid.New(), PosHint{Position: Position{SyncID: 1}}); ok {
		t.Fatal("another workspace is another stream")
	}
	id, g := ev(ids, 1, 0)
	g.Group = "issue:a"
	if _, ok, _ := w.observe(t0, "q", ws, id, g); ok {
		t.Fatal("a group is its own stream")
	}
	var b watch
	for i := 0; i < watchCap+50; i++ {
		b.observe(t0, "q", uuid.New(), uuid.New(), PosHint{Position: Position{SyncID: 1}})
	}
	if len(b.st) > watchCap {
		t.Fatalf("%d streams kept", len(b.st))
	}
	var c watch
	obs1(&c, t0, ws, map[int]uuid.UUID{}, 1, 0)
	lost := false
	for i := 0; i < aheadCap+1; i++ {
		_, _, l := c.observe(t0, "q", ws, uuid.New(), PosHint{Position: Position{SyncID: int64(10 + i)}, Prev: &PrevHint{Position: Position{SyncID: 5}, EventID: uuid.New()}})
		lost = lost || l
	}
	if !lost || len(c.st) != 0 {
		t.Fatal("an overflowing gap is dropped and reported as unresolved")
	}
}

type ackOnly struct{ mode string }

func (a ackOnly) DeliveryMode() string                                    { return a.mode }
func (ackOnly) Publish(context.Context, ...Dispatch) error                { return nil }
func (ackOnly) PublishAcked(context.Context, ...Dispatch) ([]bool, error) { return nil, nil }

type plainMode struct{ mode string }

func (p plainMode) DeliveryMode() string                     { return p.mode }
func (plainMode) Publish(context.Context, ...Dispatch) error { return nil }

func TestNewRelayAcceptsFencedPGOnlyWithAnAckPublisher(t *testing.T) {
	if _, err := NewRelay(RelayConfig{DB: nilDB{}, Publisher: plainMode{ModeFencedPG}}); err != ErrUnsafePublisher {
		t.Fatalf("fenced-pg without PublishAcked: %v", err)
	}
	if _, err := NewRelay(RelayConfig{DB: nilDB{}, Publisher: ackOnly{"made-up"}}); err != ErrUnsafePublisher {
		t.Fatalf("unknown mode: %v", err)
	}
	r, err := NewRelay(RelayConfig{DB: nilDB{}, Publisher: ackOnly{ModeFencedPG}})
	if err != nil || r.ack == nil {
		t.Fatalf("%v", err)
	}
	if r, err := NewRelay(RelayConfig{DB: nilDB{}, Publisher: plainMode{ModeFenced}}); err != nil || r.ack != nil {
		t.Fatalf("the old fenced mode is unchanged: %v", err)
	}
}
