package usage_test

import (
	"context"
	"runtime"
	"testing"
	"time"

	"github.com/manish96170/draqen-api/internal/platform/usage"
)

func TestFlushOnSizeTrigger(t *testing.T) {
	r := newRig(t, func(d *usage.Deps) { d.FlushAt = 3 })
	r.m.Start()
	defer func() { _ = r.m.Close(bg) }()
	r.m.Add(bg, ws, "emails_sent", "", 1)
	r.m.Add(bg, ws, "emails_sent", "", 1)
	if r.s.batchCount() != 0 {
		t.Fatal("flushed before the size trigger")
	}
	r.m.Add(bg, ws, "emails_sent", "", 1)
	r.waitFlush(t)
	if v, _ := r.s.Total(bg, ws, t0, "emails_sent", ""); v != 3 {
		t.Fatalf("total = %d", v)
	}
}

func TestFlushOnTimeTrigger(t *testing.T) {
	r := newRig(t, nil)
	r.m.Start()
	defer func() { _ = r.m.Close(bg) }()
	r.m.Add(bg, ws, "emails_sent", "", 1)
	if r.s.batchCount() != 0 {
		t.Fatal("flushed before the tick")
	}
	r.tk.c <- r.clk.Now()
	r.waitFlush(t)
}

func TestFlushOnShutdown(t *testing.T) {
	r := newRig(t, nil)
	r.m.Start()
	r.m.Add(bg, ws, "emails_sent", "", 4)
	if err := r.m.Close(bg); err != nil {
		t.Fatal(err)
	}
	if v, _ := r.s.Total(bg, ws, t0, "emails_sent", ""); v != 4 {
		t.Fatalf("shutdown flush lost data: %d", v)
	}
	if err := r.m.Close(bg); err != nil {
		t.Fatalf("second Close: %v", err)
	}
}

func TestNoGoroutineLeak(t *testing.T) {
	before := runtime.NumGoroutine()
	for i := 0; i < 20; i++ {
		r := newRig(t, nil)
		r.m.Start()
		r.m.Start()
		r.m.Add(bg, ws, "emails_sent", "", 1)
		_ = r.m.Close(bg)
	}
	for i := 0; i < 50 && runtime.NumGoroutine() > before; i++ {
		time.Sleep(10 * time.Millisecond)
	}
	if after := runtime.NumGoroutine(); after > before {
		t.Fatalf("goroutines %d -> %d", before, after)
	}
}

func TestUsedAddsBufferToCachedTotalAndSurvivesFlush(t *testing.T) {
	r := newRig(t, nil)
	r.m.Add(bg, ws, "emails_sent", "", 10)
	_ = r.m.Flush(bg)
	r.m.Add(bg, ws, "emails_sent", "", 3)
	if got := r.m.Used(bg, ws, "emails_sent", ""); got != 13 {
		t.Fatalf("Used = %d, want 13", got)
	}
	r.m.Add(bg, ws, "emails_sent", "", 1)
	_ = r.m.Flush(bg)
	if got := r.m.Used(bg, ws, "emails_sent", ""); got != 14 {
		t.Fatalf("Used after flush = %d (stale cache not dropped?)", got)
	}
	r.m.Gauge(bg, ws, "seats_active", 7)
	if got := r.m.Used(bg, ws, "seats_active", ""); got != 7 {
		t.Fatalf("gauge Used = %d", got)
	}
	if r.m.Used(bg, ws, "nope", "") != 0 {
		t.Fatal("unknown metric reads 0")
	}
}

func TestUsedCountsRowsInFlight(t *testing.T) {
	r := newRig(t, nil)
	r.s.gate = make(chan struct{})
	r.m.Add(bg, ws, "emails_sent", "", 5)
	go func() { _ = r.m.Flush(context.Background()) }()
	deadline := time.Now().Add(5 * time.Second)
	for r.m.Used(bg, ws, "emails_sent", "") != 5 && time.Now().Before(deadline) {
		runtime.Gosched()
	}
	if got := r.m.Used(bg, ws, "emails_sent", ""); got != 5 {
		t.Fatalf("in-flight rows invisible to Used: %d", got)
	}
	close(r.s.gate)
	r.waitFlush(t)
}
