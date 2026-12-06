package events

import (
	"testing"
	"time"
)

// Reviewer scenario A: 3 (prev 2) opens a gap, the first catch-up finds 2 unmarked; then 2 itself arrives with no prev. The late arrival raises a
// catch-up at once, the phantom gap closes (no budget is burnt), and a later real gap (9 lost, 10 prev 9) is signalled.
func TestWatchAReorderedPredecessorWithoutPrevClosesTheGap(t *testing.T) {
	x := newWorld(t)
	for n := 1; n <= 3; n++ {
		x.add(n, "", n != 2)
	}
	x.deliver(1, 0)
	x.deliver(3, 2)
	if len(x.sigs) != 1 || x.tip("") != 1 {
		t.Fatalf("%+v tip %d", x.sigs, x.tip(""))
	}
	x.mark(2)
	x.deliver(2, 0)
	if len(x.sigs) != 2 || x.sigs[1].Reason != ReasonReorder || x.tip("") != 3 || len(x.stream("").handled) != 0 {
		t.Fatalf("%+v tip %d", x.sigs, x.tip(""))
	}
	x.add(9, "", false)
	x.add(10, "", true)
	x.deliver(10, 9)
	if len(x.sigs) != 3 || x.sigs[2].From.SyncID != 3 || x.lost != 0 {
		t.Fatalf("a later real gap must be signalled: %+v lost %d", x.sigs, x.lost)
	}
	x.mark(9)
	x.tick(3 * time.Second)
	x.deliver(10, 9)
	if x.tip("") != 10 || !x.done[pos(9)] || x.lost != 0 {
		t.Fatalf("tip %d", x.tip(""))
	}
}

// Reviewer scenario B: 4 (prev 3) arrives after 1; the catch-up sees the marked 3 but 2 exists unmarked and has not arrived, so the tip cannot pass it;
// once 2 is marked a retry starts at 1 and feeds it.
func TestWatchBAnUnmarkedRowBelowAMarkedOneBlocksTheTip(t *testing.T) {
	x := newWorld(t)
	for n := 1; n <= 4; n++ {
		x.add(n, "", n != 2)
	}
	x.deliver(1, 0)
	x.deliver(4, 3)
	if x.tip("") != 1 || !x.done[pos(3)] || x.done[pos(2)] {
		t.Fatalf("tip %d", x.tip(""))
	}
	x.mark(2)
	x.tick(3 * time.Second)
	x.deliver(4, 3)
	if x.sigs[len(x.sigs)-1].From.SyncID != 1 || !x.done[pos(2)] || x.tip("") != 4 {
		t.Fatalf("%+v tip %d", x.sigs, x.tip(""))
	}
}

// Reviewer scenario: deliveries 1, 3, 5, 7 open gaps at 2, 4, 6. Whatever order the missing rows are recovered in, the tip stays below the earliest one.
func TestWatchOddDeliveriesRecoverInAnyOrderAndTheTipStaysAtTheEarliestGap(t *testing.T) {
	for name, order := range map[string][]int{"ascending": {2, 4, 6}, "descending": {6, 4, 2}, "middle first": {4, 2, 6}} {
		t.Run(name, func(t *testing.T) {
			x := newWorld(t)
			for n := 1; n <= 7; n++ {
				x.add(n, "", n%2 == 1)
			}
			for n := 1; n <= 7; n += 2 {
				x.deliver(n, n-1)
			}
			for i, n := range order {
				x.mark(n)
				x.tick(time.Minute)
				x.deliver(7, 6) // a later delivery of the stream is the retry
				if i < 2 && order[i] != 2 && !x.rows[2].marked && x.tip("") != 1 {
					t.Fatalf("with 2 missing the tip is %d", x.tip(""))
				}
				if last := x.sigs[len(x.sigs)-1]; last.From.SyncID > 1 && !x.rows[2].marked {
					t.Fatalf("the lower bound moved past the earliest gap: %+v", last)
				}
			}
			if x.tip("") != 7 || len(x.stream("").handled) != 0 {
				t.Fatalf("tip %d", x.tip(""))
			}
			for n := 1; n <= 7; n++ {
				if !x.done[pos(n)] {
					t.Fatalf("event %d never handled", n)
				}
			}
		})
	}
}

// Retries back off 2 s doubling to 60 s and never run out; a gap older than an hour is given up and counted.
func TestWatchRetriesBackOffWithoutABudgetAndAGapExpires(t *testing.T) {
	x := newWorld(t)
	x.add(1, "", true)
	x.add(2, "", false)
	x.add(3, "", true)
	x.deliver(1, 0)
	for i := 0; i < 3500; i++ {
		x.deliver(3, 2)
		x.tick(time.Second)
	}
	want := []time.Duration{2, 4, 8, 16, 32, 60, 60, 60}
	for i, w := range want {
		if d := x.sigTime[i+1].Sub(x.sigTime[i]); d != w*time.Second {
			t.Fatalf("retry %d after %v, want %vs", i, d, w)
		}
	}
	if len(x.sigs) < 50 || x.lost != 0 {
		t.Fatalf("%d signals, %d lost: retries must keep going", len(x.sigs), x.lost)
	}
	x.tick(10 * time.Minute)
	x.deliver(3, 2)
	if x.lost != 1 || x.tip("") != 3 || len(x.stream("").handled) != 0 {
		t.Fatalf("a gap older than an hour is dropped and counted: lost %d tip %d", x.lost, x.tip(""))
	}
}

// Groups are separate streams; duplicates change nothing; the handled set is bounded.
func TestWatchGroupsDuplicatesAndBounds(t *testing.T) {
	x := newWorld(t)
	x.add(1, "a", true)
	x.add(2, "b", true)
	x.add(3, "a", false)
	x.add(4, "a", true)
	x.add(5, "b", true)
	x.deliver(1, 0)
	x.deliver(2, 0)
	x.deliver(4, 3)
	x.deliver(5, 2)
	x.deliver(5, 2)
	x.deliver(1, 0)
	if x.tip("a") != 1 || x.tip("b") != 5 || len(x.stream("a").handled) != 1 {
		t.Fatalf("a: %d b: %d", x.tip("a"), x.tip("b"))
	}
	y := newWorld(t)
	y.add(1, "", true)
	y.add(2, "", false) // in flight: it blocks the tip for good
	y.deliver(1, 0)
	for n := 3; n < 3+handledCap+50; n++ {
		y.add(n, "", true)
		y.deliver(n, 2)
	}
	if len(y.stream("").handled) > handledCap || y.lost == 0 {
		t.Fatalf("%d positions kept, %d dropped", len(y.stream("").handled), y.lost)
	}
}
