package usage

import (
	"context"
	"testing"
	"time"
)

func TestRolloverClearsOnceAndResumes(t *testing.T) {
	r := newRig(t, Config{})
	ctx := context.Background()
	r.lim.set("rules.runs_per_month", 10)
	r.lim.set("translation.chars_per_month", 10)
	r.e.Add(ws, "rule_evaluations", "", 10)
	r.e.Add(ws, "translation_chars", "", 3) // not reached: no clear
	if err := r.e.Flush(ctx); err != nil {
		t.Fatal(err)
	}
	r.clk.Set(time.Date(2026, 12, 1, 3, 30, 0, 0, time.UTC))
	for i := 0; i < 3; i++ { // the daily job repeats: still one clear
		if err := r.e.Rollover(ctx); err != nil {
			t.Fatal(err)
		}
	}
	if got := r.cr.kinds(); got[KindLimitCleared] != 1 {
		t.Fatalf("kinds = %v", got)
	}
	if r.res.n == 0 {
		t.Fatal("plan_limit pauses must be resumed")
	}
	c := r.cr.emitted[len(r.cr.emitted)-1]
	if c.Kind != KindLimitCleared || !c.Period.Equal(time.Date(2026, 12, 1, 0, 0, 0, 0, time.UTC)) || c.Resource != "rule_runs" {
		t.Fatalf("clear = %+v", c)
	}
	rd, _ := r.e.Read(ctx, ws, "rule_evaluations", "")
	if rd.Value != 0 {
		t.Fatalf("the new period starts at 0, got %d", rd.Value)
	}
}

func TestRolloverBeforeAnyUseIsNoop(t *testing.T) {
	r := newRig(t, Config{})
	r.clk.Set(time.Date(2026, 12, 1, 3, 30, 0, 0, time.UTC))
	if err := r.e.Rollover(context.Background()); err != nil || len(r.cr.emitted) != 0 {
		t.Fatalf("err=%v emitted=%d", err, len(r.cr.emitted))
	}
}

func TestRolloverAllowsNewPeriodCrossing(t *testing.T) {
	r := newRig(t, Config{})
	ctx := context.Background()
	r.lim.set("rules.runs_per_month", 10)
	r.e.Add(ws, "rule_evaluations", "", 10)
	_ = r.e.Flush(ctx)
	r.clk.Set(time.Date(2026, 12, 1, 3, 30, 0, 0, time.UTC))
	_ = r.e.Rollover(ctx)
	r.e.Add(ws, "rule_evaluations", "", 10)
	_ = r.e.Flush(ctx)
	if got := r.cr.kinds(); got[KindLimitReached] != 2 {
		t.Fatalf("a new period announces its own crossing: %v", got)
	}
}

func TestClearIfBelowAfterLimitRaise(t *testing.T) {
	r := newRig(t, Config{})
	ctx := context.Background()
	r.lim.set("issues.max", 100)
	_ = r.e.SetGauge(ctx, nil, ws, "issues_active", "", 100)
	c := r.cr.emitted[len(r.cr.emitted)-1]
	if err := r.e.ClearIfBelow(ctx, c); err != nil || r.cr.kinds()[KindLimitCleared] != 0 {
		t.Fatalf("still at the limit: err=%v kinds=%v", err, r.cr.kinds())
	}
	r.lim.set("issues.max", 500)
	for i := 0; i < 2; i++ {
		if err := r.e.ClearIfBelow(ctx, c); err != nil {
			t.Fatal(err)
		}
	}
	if r.cr.kinds()[KindLimitCleared] != 1 {
		t.Fatalf("kinds = %v", r.cr.kinds())
	}
}

func TestRolloverLeavesGaugesAlone(t *testing.T) {
	r := newRig(t, Config{})
	ctx := context.Background()
	r.lim.set("teams.max", 2)
	if err := r.e.SetGauge(ctx, nil, ws, "teams_active", "", 2); err != nil {
		t.Fatal(err)
	}
	r.clk.Set(time.Date(2026, 12, 1, 3, 30, 0, 0, time.UTC))
	if err := r.e.Rollover(ctx); err != nil {
		t.Fatal(err)
	}
	if r.cr.kinds()[KindLimitCleared] != 0 {
		t.Fatalf("a gauge has no period reset: %v", r.cr.kinds())
	}
}
