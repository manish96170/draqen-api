package events

import (
	"context"
	"testing"

	"github.com/google/uuid"
)

func hint(sync int64, prev int64) PosHint {
	h := PosHint{Position: Position{SyncID: sync, Seq: 0, Micros: sync}}
	if prev > 0 {
		h.Prev = &PrevHint{Position: Position{SyncID: prev, Micros: prev}, EventID: uuid.New()}
	}
	return h
}

func TestPositionOrder(t *testing.T) {
	a, b := Position{1, 0, 5}, Position{1, 1, 0}
	if !a.Less(b) || b.Less(a) || a.Less(a) || !(Position{0, 9, 9}).Less(Position{1, 0, 0}) {
		t.Fatal("positions order by sync id, seq, micros")
	}
}

func TestWatchRaisesGapAndReorderNeverOnFirstSight(t *testing.T) {
	var w watch
	ws := uuid.New()
	if _, ok := w.observe("q", ws, hint(3, 2)); ok {
		t.Fatal("the first sight of a stream is no evidence of a gap")
	}
	if _, ok := w.observe("q", ws, hint(4, 3)); ok {
		t.Fatal("in order")
	}
	s, ok := w.observe("q", ws, hint(7, 6)) // 5 and 6 were never seen
	if !ok || s.Reason != ReasonGap || s.From.SyncID != 4 || s.To.SyncID != 7 {
		t.Fatalf("gap: %+v %v", s, ok)
	}
	s, ok = w.observe("q", ws, hint(5, 4)) // late
	if !ok || s.Reason != ReasonReorder || s.From.SyncID != 5 || s.To.SyncID != 7 {
		t.Fatalf("reorder: %+v %v", s, ok)
	}
	if _, ok := w.observe("q", uuid.New(), hint(1, 0)); ok {
		t.Fatal("another workspace is another stream")
	}
	g := hint(2, 0)
	g.Group = "issue:a"
	if _, ok := w.observe("q", ws, g); ok {
		t.Fatal("a group is its own stream")
	}
}

func TestWatchIsBounded(t *testing.T) {
	var w watch
	for i := 0; i < watchCap+50; i++ {
		w.observe("q", uuid.New(), hint(1, 0))
	}
	if len(w.hw) > watchCap {
		t.Fatalf("%d streams kept", len(w.hw))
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
