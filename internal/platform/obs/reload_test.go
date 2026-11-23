package obs

import (
	"context"
	"errors"
	"runtime"
	"sync"
	"sync/atomic"
	"testing"
	"time"

	"github.com/manish96170/draqen-api/internal/platform/clock"
)

type box struct {
	v    atomic.Value
	n    atomic.Int32
	fail atomic.Bool
}

func (b *box) src(context.Context) (string, error) {
	b.n.Add(1)
	if b.fail.Load() {
		return "", errors.New("down")
	}
	return b.v.Load().(string), nil
}

func TestReloadWithin60s(t *testing.T) {
	fc, b := clock.Fake(t0), &box{}
	b.v.Store("standard")
	r := NewReloader(b.src, fc, time.Hour)
	if r.Current() != Standard {
		t.Fatal("initial")
	}
	b.v.Store("full")
	fc.Advance(59 * time.Second)
	if r.Current() != Standard {
		t.Fatal("refreshed early")
	}
	fc.Advance(time.Second)
	if r.Current() != Full {
		t.Fatalf("not reloaded within 60 s (interval must be capped): %v", r.Current())
	}
}

func TestReloadCachesBetweenIntervals(t *testing.T) {
	fc, b := clock.Fake(t0), &box{}
	b.v.Store("minimal")
	r := NewReloader(b.src, fc, 10*time.Second)
	r.Current()
	b.v.Store("full")
	fc.Advance(9 * time.Second)
	if r.Current() != Minimal || b.n.Load() != 1 {
		t.Fatal("source read before the interval")
	}
	fc.Advance(time.Second)
	if r.Current() != Full || b.n.Load() != 2 {
		t.Fatal("not refreshed at the interval")
	}
}

func TestReloadKeepsLastGoodOnBadSource(t *testing.T) {
	fc, b := clock.Fake(t0), &box{}
	b.v.Store("full")
	r := NewReloader(b.src, fc, 0)
	if r.Current() != Full {
		t.Fatal("initial")
	}
	for _, bad := range []string{"", "loud", "FULLY", "9"} {
		b.v.Store(bad)
		fc.Advance(time.Minute)
		if r.Current() != Full {
			t.Fatalf("invalid %q changed level to %v", bad, r.Current())
		}
	}
	b.fail.Store(true)
	fc.Advance(time.Minute)
	if r.Current() != Full {
		t.Fatal("source error changed level")
	}
	b.fail.Store(false)
	b.v.Store(" Minimal ")
	fc.Advance(time.Minute)
	if r.Current() != Minimal {
		t.Fatal("recovery")
	}
}

func TestReloadDefaultsAndNilSource(t *testing.T) {
	if NewReloader(nil, nil, 0).Current() != DefaultLevel {
		t.Fatal("nil source must stay at the default")
	}
	if r := NewReloader(nil, nil, time.Hour); r.every != MaxReloadInterval {
		t.Fatalf("cap: %v", r.every)
	}
	if r := NewReloader(nil, nil, -1); r.every != DefaultReloadInterval {
		t.Fatalf("default: %v", r.every)
	}
}

func TestReloadHungSourceIsBoundedAndPanicSafe(t *testing.T) {
	fc, stop := clock.Fake(t0), make(chan struct{})
	r := NewReloader(func(context.Context) (string, error) { <-stop; return "full", nil }, fc, time.Second)
	start := time.Now()
	if r.Current() != DefaultLevel || time.Since(start) > 5*time.Second {
		t.Fatal("hung source must time out")
	}
	close(stop)
	p := NewReloader(func(context.Context) (string, error) { panic("secret=zzz") }, fc, time.Second)
	if p.Current() != DefaultLevel {
		t.Fatal("panic")
	}
}

func TestReloadConcurrentNoLeak(t *testing.T) {
	fc, b := clock.Fake(t0), &box{}
	b.v.Store("full")
	r := NewReloader(b.src, fc, time.Second)
	before := runtime.NumGoroutine()
	var wg sync.WaitGroup
	for i := 0; i < 50; i++ {
		wg.Add(1)
		go func() {
			defer wg.Done()
			for j := 0; j < 20; j++ {
				fc.Advance(time.Second)
				r.Current()
			}
		}()
	}
	wg.Wait()
	time.Sleep(50 * time.Millisecond)
	if after := runtime.NumGoroutine(); after > before+2 {
		t.Fatalf("goroutines %d -> %d", before, after)
	}
}

func TestEnvSourceAndParse(t *testing.T) {
	s, _ := EnvSource(func(k string) string {
		if k != "OBS_LEVEL" {
			t.Fatal(k)
		}
		return "Full"
	})(context.Background())
	if l, err := ParseLevel(s); err != nil || l != Full {
		t.Fatal(l, err)
	}
	if _, err := ParseLevel("verbose"); err == nil {
		t.Fatal("unknown must error")
	}
	if Level(5).Valid() || Level(-1).Valid() || Level(5).String() != "level(5)" || Standard.String() != "standard" {
		t.Fatal("level helpers")
	}
	if StaticLevel(Level(9))() != DefaultLevel {
		t.Fatal("static invalid")
	}
}
