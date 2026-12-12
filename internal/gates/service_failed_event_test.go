package gates_test

import (
	"testing"
	"time"

	"github.com/google/uuid"

	"github.com/manish96170/draqen-api/internal/gates"
	"github.com/manish96170/draqen-api/internal/platform/clock"
)

func failedOut(n int, ni bool) *gates.Outcome {
	o := &gates.Outcome{NonInteractive: ni}
	for i := 0; i < n; i++ {
		o.Failures = append(o.Failures, gates.GateFailure{GateID: id("g" + string(rune('a'+i))), GateType: "comment_required", Missing: []gates.Missing{{Field: "comment", Reason: "comment_missing"}}})
	}
	return o
}

// F06-RULE-25: the key carries a 10 s bucket per (issue, primary gate, actor): same bucket same key, next bucket another, other actor another.
func TestRule25FailedEventKeyIsRateBucketed(t *testing.T) {
	at := func(sec int) *clock.FakeClock { return clock.Fake(time.Date(2026, 12, 12, 10, 0, sec, 0, time.UTC)) }
	key := func(c *clock.FakeClock, ch *gates.Change) string {
		ev, ok := gates.FailedEvent(clock.WithContext(bg, c), ch, failedOut(2, false))
		if !ok {
			t.Fatal("no event")
		}
		return ev.IdempotencyKey
	}
	ch := change()
	k0 := key(at(1), ch)
	if key(at(9), ch) != k0 {
		t.Error("two attempts in one 10 s window must share a key")
	}
	if key(at(11), ch) == k0 {
		t.Error("the next window needs its own key")
	}
	other := change()
	other.Actor.ActorID = uuid.New()
	if key(at(1), other) == k0 {
		t.Error("another actor needs its own key")
	}
}

func TestFailedEventPayload(t *testing.T) {
	ch := change()
	ch.Via = "rule"
	ev, ok := gates.FailedEvent(bg, ch, failedOut(2, true))
	if !ok || ev.Type != "gate.failed" || ev.Entity.ID != ch.IssueID {
		t.Fatalf("%+v", ev)
	}
	p := ev.Payload.(map[string]any)
	if p["gate_id"] != id("ga") || p["via"] != "rule" || p["prompt_issued"] != false || len(p["gates"].([]map[string]any)) != 2 {
		t.Fatalf("%+v", p)
	}
}

func TestFailedEventNothingToEmit(t *testing.T) {
	create := change()
	create.IssueID = uuid.Nil
	for name, tc := range map[string]struct {
		ch  *gates.Change
		out *gates.Outcome
	}{"pass": {change(), &gates.Outcome{}}, "nil": {change(), nil}, "create has no issue yet": {create, failedOut(1, false)}} {
		if _, ok := gates.FailedEvent(bg, tc.ch, tc.out); ok {
			t.Errorf("%s: emitted", name)
		}
	}
}
