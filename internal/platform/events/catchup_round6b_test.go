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

// Round 6, finding 3: the healthy rows behind a blocker are not delivered again on every pass: six passes feed each of the 100 rows once; the blocker, relayed later, is
// found by position and the tip moves to the end.
func TestRowsBehindABlockerAreNotDeliveredAgainOnEveryPass(t *testing.T) {
	w := newWorld(t)
	w.add(1, false)
	w.addMany(2, 101, true)
	for i := 0; i < 6; i++ { // a minute of back-offs: well within the five minutes between two full passes
		_, _ = w.catchUp(context.Background())
		w.clk.Set(time.UnixMicro(w.state().NextAt))
	}
	if w.feeds != 100 {
		t.Fatalf("%d Deliver calls for 100 rows", w.feeds)
	}
	w.mark(1)
	if _, err := w.catchUp(context.Background()); err != nil || w.feeds > 202 || w.state().Tip != pos(101) || w.effect(1) != 1 { // the end of the episode reads from the tip once more
		t.Fatalf("%v feeds %d %+v", err, w.feeds, w.state())
	}
}

// Pending rows are attempted at most maxRecheckFeeds times a pass and each gets its turn.
func TestPendingRowsAreAttemptedWithinTheBudgetAndInTurn(t *testing.T) {
	w := newWorld(t)
	w.addMany(1, 25, false)
	w.add(26, true)
	if _, err := w.catchUp(context.Background()); err != nil {
		t.Fatal(err)
	}
	for n := 1; n <= 25; n++ {
		w.mark(n)
	}
	var mu sync.Mutex
	attempts := map[uuid.UUID]int{}
	w.onFeed = func(id uuid.UUID) error {
		mu.Lock()
		attempts[id]++
		mu.Unlock()
		return errBoom
	}
	for pass := 1; pass <= 3; pass++ {
		w.clk.Advance(2 * time.Minute)
		_, _ = w.catchUp(context.Background())
		mu.Lock()
		total := 0
		for _, n := range attempts {
			total += n
		}
		mu.Unlock()
		if total > pass*maxRecheckFeeds {
			t.Fatalf("pass %d: %d attempts", pass, total)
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
