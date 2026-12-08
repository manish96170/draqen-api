package translation_test

import (
	"sync"
	"sync/atomic"
	"testing"
	"time"

	"github.com/manish96170/draqen-api/internal/translation"
)

func TestCommitSettlesReleaseGivesBackAndBothAreIdempotent(t *testing.T) {
	b, led, m, _ := newBudget(t, i64(1000))
	p := translation.Provider{ID: "a", HardCap: true}
	res, _ := b.Reserve(ctx, wsA, p, 100, nil)
	o := translation.Outcome{RequestID: "r1", Billed: 80, Requests: 1, CostMicros: i64(7)}
	for i := 0; i < 3; i++ {
		if err := b.Commit(ctx, res, o); err != nil {
			t.Fatal(err)
		}
	}
	if u := led.Usage(wsA, t0, "a"); u.Chars != 80 || u.Requests != 1 || *u.CostMicros != 7 || m.plan.Load() != 80 || m.prov.Load() != 80 {
		t.Fatalf("%+v plan=%d prov=%d", u, m.plan.Load(), m.prov.Load())
	}
	res2, _ := b.Reserve(ctx, wsA, p, 50, nil)
	_ = b.Release(ctx, res2, "r2", true)
	_ = b.Release(ctx, res2, "r2", true)
	if u := led.Usage(wsA, t0, "a"); u.Chars != 80 || u.Failures != 1 {
		t.Fatalf("release: %+v", u)
	}
}

func TestMonthWindowRollsOver(t *testing.T) {
	b, led, _, clk := newBudget(t, i64(10))
	p := translation.Provider{ID: "a", HardCap: true}
	if _, err := b.Reserve(ctx, wsA, p, 10, nil); err != nil {
		t.Fatal(err)
	}
	clk.Set(time.Date(2027, 1, 1, 0, 0, 0, 0, time.UTC))
	if _, err := b.Reserve(ctx, wsA, p, 10, nil); err != nil {
		t.Fatalf("a new month starts empty: %v", err)
	}
	if led.Usage(wsA, t0, "a").Chars != 10 || led.Usage(wsA, clk.Now(), "a").Chars != 10 {
		t.Fatal("months not separated")
	}
}

func TestTenantIsolationOfBudgets(t *testing.T) {
	b, led, _, _ := newBudget(t, i64(10))
	p := translation.Provider{ID: "a", HardCap: true}
	_, _ = b.Reserve(ctx, wsA, p, 10, nil)
	if _, err := b.Reserve(ctx, wsB, p, 10, nil); err != nil {
		t.Fatalf("B must not see A's usage: %v", err)
	}
	if led.Usage(wsB, t0, "a").Chars != 10 {
		t.Fatal("B usage")
	}
}

func TestConcurrentReservationsNeverExceedTheCap(t *testing.T) {
	b, led, _, _ := newBudget(t, i64(1000))
	var ok atomic.Int64
	var wg sync.WaitGroup
	for i := 0; i < 64; i++ {
		wg.Add(1)
		go func(i int) {
			defer wg.Done()
			p := translation.Provider{ID: []string{"x", "y", "z"}[i%3], HardCap: true}
			for j := 0; j < 10; j++ {
				if _, err := b.Reserve(ctx, wsA, p, 7, nil); err == nil {
					ok.Add(7)
				}
			}
		}(i)
	}
	wg.Wait()
	total := led.Usage(wsA, t0, "x").Chars + led.Usage(wsA, t0, "y").Chars + led.Usage(wsA, t0, "z").Chars
	if total > 1000 || total != ok.Load() || total < 994 {
		t.Fatalf("total %d granted %d", total, ok.Load())
	}
}
