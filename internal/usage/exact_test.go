package usage

import (
	"context"
	"testing"
)

// RULE-8: rule_evaluations is exact. It never enters the buffer, so there is no unflushed window and no soft overshoot.
func TestRuleEvaluationsAreExact(t *testing.T) {
	r := newRig(t, Config{})
	ctx := context.Background()
	r.lim.set("rules.runs_per_month", 10)
	r.e.Add(ws, "rule_evaluations", "", 5) // refused: the buffered path is not for this metric
	if r.e.Dropped() != 1 {
		t.Fatalf("buffered Add of an exact metric must be refused, dropped = %d", r.e.Dropped())
	}
	for i := 0; i < 10; i++ {
		if err := r.e.AddExact(ctx, nil, ws, "rule:a", 1); err != nil {
			t.Fatal(err)
		}
	}
	if r.st.exact != 10 || r.st.applied != 10 {
		t.Fatalf("every increment hits the store directly: exact=%d applied=%d", r.st.exact, r.st.applied)
	}
	if got, _ := r.st.Total(ctx, ws, monthStart(t0), "rule_evaluations", ""); got != 10 {
		t.Fatalf("plan total = %d, want 10 with no flush", got)
	}
	if got, _ := r.st.Total(ctx, ws, monthStart(t0), "rule_evaluations", "rule:a"); got != 10 {
		t.Fatalf("breakdown = %d", got)
	}
	if got := r.cr.kinds(); got[KindLimitReached] != 1 || got[KindWarning80] != 1 || got[KindWarning95] != 1 {
		t.Fatalf("kinds = %v", got)
	}
	if c := r.cr.emitted[len(r.cr.emitted)-1]; c.Behavior != BehaviorPaused || c.Resource != "rule_runs" {
		t.Fatalf("crossing = %+v", c)
	}
	d, err := r.e.Check(ctx, ws, "rule_evaluations", 1)
	if err != nil || d.Allowed || d.Used != 10 {
		t.Fatalf("exact check at the limit: %+v %v", d, err)
	}
}

func TestAddExactValidation(t *testing.T) {
	r := newRig(t, Config{})
	for _, n := range []int64{0, -1} {
		if err := r.e.AddExact(context.Background(), nil, ws, "", n); err != ErrBadValue {
			t.Errorf("n=%d: %v", n, err)
		}
	}
	r.lim.e = errBoom
	if err := r.e.AddExact(context.Background(), nil, ws, "", 1); err == nil || r.st.exact != 0 {
		t.Fatal("an unreadable limit must refuse the write")
	}
}
