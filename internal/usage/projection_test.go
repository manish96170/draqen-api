package usage

import (
	"context"
	"testing"
	"time"
)

func TestProjection(t *testing.T) {
	r := newRig(t, Config{})
	p := time.Date(2026, 11, 1, 0, 0, 0, 0, time.UTC)
	day := func(d int) time.Time { return p.AddDate(0, 0, d-1).Add(5 * time.Hour) }
	cases := []struct {
		name         string
		now          time.Time
		used, limit  int64
		shown, exhst bool
		proj         int64
	}{
		{"day 2 hidden", day(2), 50, 100, false, false, 0},
		{"day 3 shown", day(3), 30, 100, true, true, 300},
		{"under 20 percent hidden", day(10), 19, 100, false, false, 0},
		{"exactly 20 percent shown", day(10), 20, 100, true, false, 60},
		{"unlimited hidden", day(10), 50, 0, false, false, 0},
		{"no usage hidden", day(10), 0, 100, false, false, 0},
		{"overflow clamps", day(10), 1<<62 + 5, 1 << 62, true, true, 1<<63 - 1},
	}
	for _, c := range cases {
		got := r.e.Project(p, c.now, c.used, c.limit)
		if got.Shown != c.shown || got.Exhausts != c.exhst || (c.shown && got.Projected != c.proj) {
			t.Errorf("%s: %+v", c.name, got)
		}
	}
}

func TestCheckDecision(t *testing.T) {
	r := newRig(t, Config{})
	ctx := context.Background()
	r.lim.set("translation.chars_per_month", 100)
	r.e.Add(ws, "translation_chars", "", 90)
	d, err := r.e.Check(ctx, ws, "translation_chars", 10)
	if err != nil || !d.Allowed || d.Used != 90 || d.Limit != 100 {
		t.Fatalf("at the limit exactly: %+v %v", d, err)
	}
	if d, _ = r.e.Check(ctx, ws, "translation_chars", 11); d.Allowed || d.Behavior != BehaviorBlocked {
		t.Fatalf("over: %+v", d)
	}
	if d, _ = r.e.Check(ctx, ws, "api_requests", 5); d.Allowed {
		t.Log("api_requests has no rule")
	}
	if _, err := r.e.Check(ctx, ws, "api_requests", 5); err != ErrNoLimitRule {
		t.Fatalf("err = %v", err)
	}
	r.lim.e = errBoom
	if d, err = r.e.Check(ctx, ws, "translation_chars", 1); err == nil || d.Allowed {
		t.Fatalf("an unreadable limit fails closed: %+v %v", d, err)
	}
}
