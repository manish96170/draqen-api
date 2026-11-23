package clock

import (
	"context"
	"sync"
	"testing"
	"time"
)

var t0 = time.Date(2026, 11, 23, 10, 0, 0, 0, time.FixedZone("x", 3600))

func TestFakeNowAdvanceSet(t *testing.T) {
	f := Fake(t0)
	if !f.Now().Equal(t0) || f.Now().Location() != time.UTC {
		t.Fatalf("Now = %v, want %v in UTC", f.Now(), t0)
	}
	f.Advance(90 * time.Second)
	if got := f.Now().Sub(t0); got != 90*time.Second {
		t.Fatalf("advance = %v", got)
	}
	f.Set(t0.Add(-time.Hour))
	if !f.Now().Equal(t0.Add(-time.Hour)) || f.Now().Location() != time.UTC {
		t.Fatalf("Set = %v", f.Now())
	}
}

func TestFakeConcurrent(t *testing.T) {
	f := Fake(t0)
	var wg sync.WaitGroup
	for i := 0; i < 50; i++ {
		wg.Add(1)
		go func() { defer wg.Done(); f.Advance(time.Second); _ = f.Now() }()
	}
	wg.Wait()
	if got := f.Now().Sub(t0); got != 50*time.Second {
		t.Fatalf("got %v", got)
	}
}

func TestSystemIsUTC(t *testing.T) {
	n := System().Now()
	if n.Location() != time.UTC || time.Since(n) > time.Minute {
		t.Fatalf("bad system now %v", n)
	}
}

func TestFromFallsBackAndReads(t *testing.T) {
	if _, ok := From(context.Background()).(system); !ok {
		t.Fatal("want System fallback")
	}
	f := Fake(t0)
	if From(WithContext(context.Background(), f)) != Clock(f) {
		t.Fatal("want stored clock")
	}
	ctx := WithContext(context.Background(), nil)
	if _, ok := From(ctx).(system); !ok {
		t.Fatal("nil clock must not be stored")
	}
}
