package events

import (
	"context"
	"sync"
	"testing"
	"time"

	"github.com/google/uuid"
)

// Round 6, finding 2: a pass that ends because of handler failures starts the hour clock, also when it is cut short after five failures in a row. 300 failing rows, a
// pass of five per minute: the clock runs from the first pass and the expiry applies when a pass reaches the end.
func TestAFailureStreakStartsTheClock(t *testing.T) {
	w := newWorld(t)
	w.addMany(1, 300, true)
	w.onFeed = func(uuid.UUID) error { return errBoom }
	_, _ = w.catchUp(context.Background())
	if w.state().GapSince == 0 {
		t.Fatal("the clock must run from the first failing pass")
	}
	for i := 0; i < 140 && w.state().Tip != pos(300); i++ {
		w.clk.Advance(time.Minute)
		_, _ = w.catchUp(context.Background())
	}
	if s := w.state(); s.Tip != pos(300) || w.m.get("consumer_catchup_unresolved_total") != 1 {
		t.Fatalf("the expiry must apply: %+v", s)
	}
}

// Every blocked pass ends at the tip, so the next one reads the healthy rows behind the blocker again: six passes deliver each of the 100 rows six times (the inbox makes the
// effect once). This is the cost of not trusting a kept cursor (a row may commit below it), documented in the PR.
func TestEveryBlockedPassStartsAgainAtTheTip(t *testing.T) {
	w := newWorld(t)
	w.add(1, false)
	w.addMany(2, 101, true)
	for i := 0; i < 6; i++ {
		_, _ = w.catchUp(context.Background())
		if s := w.state(); s.Cursor != s.Tip || s.Blocked || len(s.Pend) != 0 {
			t.Fatalf("pass %d: %+v", i, s)
		}
		w.clk.Set(time.UnixMicro(w.state().NextAt))
	}
	if w.feeds != 600 {
		t.Fatalf("%d Deliver calls", w.feeds)
	}
	for n := 2; n <= 101; n++ {
		if w.effect(n) != 1 {
			t.Fatalf("row %d", n)
		}
	}
	w.mark(1)
	if _, err := w.catchUp(context.Background()); err != nil || w.state().Tip != pos(101) || w.effect(1) != 1 {
		t.Fatalf("%v %+v", err, w.state())
	}
}

func TestPendingRowsAreAttemptedWithinTheBudgetAndInTurn(t *testing.T) {
	old := catchupLimit
	catchupLimit = 26
	t.Cleanup(func() { catchupLimit = old })
	w := newWorld(t)
	w.d.cfg.PassBudget = time.Nanosecond // one page per call
	w.addMany(1, 25, false)
	w.addMany(26, 226, true) // eight pages: the pass spans eight calls
	if _, err := w.catchUp(context.Background()); err != nil {
		t.Fatal(err)
	}
	for n := 1; n <= 25; n++ {
		w.mark(n)
	}
	var mu sync.Mutex
	attempts, pend := map[uuid.UUID]int{}, map[uuid.UUID]bool{}
	for n := 1; n <= 25; n++ {
		pend[w.rows[n].id] = true
	}
	w.onFeed = func(id uuid.UUID) error {
		mu.Lock()
		attempts[id]++
		mu.Unlock()
		if pend[id] {
			return errBoom
		}
		return nil
	}
	for call := 1; call <= 5; call++ {
		before := total(&mu, attempts, w, 25)
		_, _ = w.catchUp(context.Background())
		if got := total(&mu, attempts, w, 25) - before; got > maxRecheckFeeds/2 {
			t.Fatalf("call %d: %d attempts on pending rows, at most %d", call, got, maxRecheckFeeds/2)
		}
	}
	mu.Lock()
	defer mu.Unlock()
	for n := 1; n <= 25; n++ {
		if attempts[w.rows[n].id] == 0 {
			t.Fatalf("pending row %d never had its turn", n)
		}
	}
}

func total(mu *sync.Mutex, attempts map[uuid.UUID]int, w *world, rows int) (n int) {
	mu.Lock()
	defer mu.Unlock()
	for i := 1; i <= rows; i++ {
		n += attempts[w.rows[i].id]
	}
	return n
}
