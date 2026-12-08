package obs

import (
	"context"
	"runtime"
	"sync"
	"testing"
	"time"

	"github.com/manish96170/draqen-api/internal/platform/clock"
)

func TestReloadHungSourceIsBoundedAndPanicSafe(t *testing.T) {
	fc, stop := clock.Fake(t0), make(chan struct{})
	r := NewReloader(func(context.Context) (string, error) { <-stop; return "full", nil }, fc, time.Second)
	// Current must return while the source is still blocked: only the source timeout can release it. The select is
	// a failure cut-off, not a measurement.
	got := make(chan Level, 1)
	go func() { got <- r.Current() }()
	select {
	case l := <-got:
		if l != DefaultLevel {
			t.Fatal("hung source must keep the default level")
		}
	case <-time.After(30 * time.Second):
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
	// The refresh goroutines exit on their own once published: poll until the count is back to the baseline. The
	// 10 s is a failure cut-off, not a delay.
	deadline := time.Now().Add(10 * time.Second)
	after := runtime.NumGoroutine()
	for after > before+2 && time.Now().Before(deadline) {
		runtime.Gosched()
		time.Sleep(time.Millisecond)
		after = runtime.NumGoroutine()
	}
	if after > before+2 {
		t.Fatalf("goroutines %d -> %d", before, after)
	}
}
