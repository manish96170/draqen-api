package events

import (
	"context"
	"sync"
	"testing"
	"time"

	"github.com/google/uuid"
)

// The back-off starts at 2 s, doubles to 60 s and has no budget: a stream blocked by an unrelayed row is retried 30 times and a call inside the back-off reads nothing.
func TestBackoffDoublesFromTwoSecondsToAMinuteWithoutABudget(t *testing.T) {
	w := newWorld(t)
	w.add(1, false)
	w.addMany(2, 3, true)
	var got []time.Duration
	for i := 0; i < 30; i++ {
		if _, err := w.catchUp(context.Background()); err != nil {
			t.Fatal(err)
		}
		d := time.UnixMicro(w.state().NextAt).Sub(w.clk.Now())
		got = append(got, d)
		w.froms = nil
		w.clk.Advance(d - time.Microsecond)
		if n, _ := w.catchUp(context.Background()); n != 0 || len(w.froms) != 0 {
			t.Fatalf("pass %d started %v inside the back-off", i, time.Microsecond)
		}
		w.clk.Advance(time.Microsecond)
	}
	want := []time.Duration{2, 4, 8, 16, 32, 60, 60, 60}
	for i, d := range want {
		if got[i] != d*time.Second {
			t.Fatalf("pass %d waits %v, want %vs", i, got[i], d)
		}
	}
	if got[29] != time.Minute {
		t.Fatal("there is no retry budget and the back-off stays at its maximum")
	}
}

// An unrelayed row blocks the tip for one hour from the first blocked pass; then it is given up, counted, and the stream moves on.
func TestAGapIsGivenUpAfterOneHourAndNotBefore(t *testing.T) {
	w := newWorld(t)
	w.add(1, false)
	w.addMany(2, 3, true)
	for w.clk.Now().Sub(t0) < gapMaxAge {
		if _, err := w.catchUp(context.Background()); err != nil {
			t.Fatal(err)
		}
		if w.state().Tip != (Position{}) || w.m.get("consumer_catchup_unresolved_total") != 0 {
			t.Fatalf("given up after %v", w.clk.Now().Sub(t0))
		}
		w.clk.Advance(time.Minute)
	}
	w.clk.Advance(time.Minute)
	if _, err := w.catchUp(context.Background()); err != nil {
		t.Fatal(err)
	}
	s := w.state()
	if s.Tip != pos(3) || s.GapSince != 0 || len(s.Gaps) != 1 || w.m.get("consumer_catchup_unresolved_total") != 1 {
		t.Fatalf("%+v", s)
	}
}

func TestSparseQueueIsReadInOnePageBehindManyOtherRows(t *testing.T) {
	w := newWorld(t)
	w.add(1, true)
	for n := 2; n <= 5001; n++ {
		w.add(n, true).other = true
	}
	w.add(5002, true)
	if n, err := w.catchUp(context.Background()); err != nil || n != 2 || len(w.froms) != 1 || w.state().Tip != pos(5002) {
		t.Fatalf("%d %v %d reads", n, err, len(w.froms))
	}
}

// A panic in a handler and a cancelled context both release the lease, keep the progress made and start the back-off.
func TestPanicAndCancelReleaseTheLeaseKeepProgressAndBackOff(t *testing.T) {
	for _, mode := range []string{"panic", "cancel"} {
		t.Run(mode, func(t *testing.T) {
			w := newWorld(t)
			w.addMany(1, 5, true)
			ctx, cancel := context.WithCancel(context.Background())
			w.onFeed = func(id uuid.UUID) error {
				if id != w.rows[3].id {
					return nil
				}
				if mode == "panic" {
					panic("handler")
				}
				cancel()
				return ctx.Err()
			}
			func() {
				defer func() { _ = recover() }()
				_, _ = w.catchUp(ctx)
			}()
			s := w.state()
			if s.Token != "" || s.Tip != pos(2) || s.NextAt == 0 {
				t.Fatalf("%+v", s)
			}
			w.onFeed = nil
			w.clk.Advance(gapBackoff)
			if _, err := w.catchUp(context.Background()); err != nil || w.state().Tip != pos(5) {
				t.Fatalf("%v %+v", err, w.state())
			}
		})
	}
}

func TestConcurrentCallersNeverOverlap(t *testing.T) {
	w := newWorld(t)
	w.addMany(1, 2500, true)
	var wg sync.WaitGroup
	for i := 0; i < 8; i++ {
		wg.Add(1)
		go func() { defer wg.Done(); _, _ = w.catchUp(context.Background()) }()
	}
	wg.Wait()
	if w.maxHold != 1 || w.state().Tip != pos(2500) || w.state().Token != "" {
		t.Fatalf("%d holders at once, %+v", w.maxHold, w.state())
	}
}
