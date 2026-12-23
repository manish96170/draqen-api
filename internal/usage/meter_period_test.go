package usage

import (
	"context"
	"sync"
	"testing"
	"time"
)

func TestPeriodBoundaryUsesNewMonth(t *testing.T) {
	r := newRig(t, Config{})
	ctx := context.Background()
	r.clk.Set(time.Date(2026, 11, 30, 23, 59, 59, 0, time.UTC))
	r.e.Add(ws, "api_requests", "", 1)
	r.clk.Set(time.Date(2026, 12, 1, 0, 0, 0, 0, time.UTC))
	r.e.Add(ws, "api_requests", "", 2)
	if err := r.e.Flush(ctx); err != nil {
		t.Fatal(err)
	}
	nov, _ := r.st.Total(ctx, ws, time.Date(2026, 11, 1, 0, 0, 0, 0, time.UTC), "api_requests", "")
	dec, _ := r.st.Total(ctx, ws, time.Date(2026, 12, 1, 0, 0, 0, 0, time.UTC), "api_requests", "")
	if nov != 1 || dec != 2 {
		t.Fatalf("nov=%d dec=%d", nov, dec)
	}
}

func TestConcurrentAddsExact(t *testing.T) {
	r := newRig(t, Config{FlushAt: 1 << 30})
	var wg sync.WaitGroup
	for g := 0; g < 50; g++ {
		wg.Add(1)
		go func() {
			defer wg.Done()
			for i := 0; i < 200; i++ {
				r.e.Add(ws, "api_requests", "", 1)
			}
		}()
	}
	wg.Wait()
	if err := r.e.Flush(context.Background()); err != nil {
		t.Fatal(err)
	}
	if got, _ := r.st.Total(context.Background(), ws, monthStart(t0), "api_requests", ""); got != 10000 {
		t.Fatalf("stored = %d, want 10000", got)
	}
}
