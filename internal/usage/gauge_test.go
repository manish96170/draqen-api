package usage

import (
	"context"
	"testing"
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
