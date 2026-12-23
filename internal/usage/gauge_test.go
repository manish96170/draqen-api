package usage

import (
	"context"
	"testing"
	"time"
)

func TestGaugeThresholdsInCallerTx(t *testing.T) {
	r := newRig(t, Config{})
	ctx := context.Background()
	r.lim.set("issues.max", 250)
	if err := r.e.SetGauge(ctx, nil, ws, "issues_active", "", 200); err != nil {
		t.Fatal(err)
	}
	if got := r.cr.kinds(); got[KindWarning80] != 1 || len(got) != 1 {
		t.Fatalf("kinds = %v", got)
	}
	if err := r.e.SetGauge(ctx, nil, ws, "issues_active", "", 250); err != nil {
		t.Fatal(err)
	}
	if got := r.cr.kinds(); got[KindLimitReached] != 1 || got[KindWarning95] != 1 || got[KindWarning80] != 1 {
		t.Fatalf("kinds = %v", got)
	}
	rd, _ := r.e.Read(ctx, ws, "issues_active", "")
	if rd.Value != 250 {
		t.Fatalf("gauge read = %+v", rd)
	}
}

func TestSetGaugeValidation(t *testing.T) {
	r := newRig(t, Config{})
	ctx := context.Background()
	for _, c := range []struct {
		metric string
		v      int64
		want   error
	}{{"nope", 1, ErrUnknownMetric}, {"api_requests", 1, ErrNotGauge}, {"issues_active", -1, ErrBadValue}} {
		if err := r.e.SetGauge(ctx, nil, ws, c.metric, "", c.v); err != c.want {
			t.Errorf("%s: got %v want %v", c.metric, err, c.want)
		}
	}
}

// RULE-9: a gauge has no period reset; a value set in one month still reads, and counts toward thresholds, in the next.
func TestGaugePersistsAcrossPeriods(t *testing.T) {
	r := newRig(t, Config{})
	ctx := context.Background()
	r.lim.set("teams.max", 10)
	if err := r.e.SetGauge(ctx, nil, ws, "teams_active", "", 4); err != nil {
		t.Fatal(err)
	}
	r.clk.Set(time.Date(2027, 2, 3, 0, 0, 0, 0, time.UTC)) // two months later
	rd, err := r.e.Read(ctx, ws, "teams_active", "")
	if err != nil || rd.Value != 4 {
		t.Fatalf("gauge in a later month = %+v %v", rd, err)
	}
	d, err := r.e.Check(ctx, ws, "teams_active", 6)
	if err != nil || !d.Allowed || d.Used != 4 {
		t.Fatalf("check in a later month = %+v %v", d, err)
	}
	if d, _ = r.e.Check(ctx, ws, "teams_active", 7); d.Allowed {
		t.Fatal("4 + 7 exceeds the limit of 10")
	}
}
