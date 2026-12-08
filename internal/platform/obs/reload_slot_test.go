package obs

import (
	"testing"
	"time"

	"github.com/manish96170/draqen-api/internal/platform/clock"
)

// The refresh goroutine is held right after it publishes its result. If the slot were
// released only after that point, the second refresh would find it busy and be skipped.
func TestReloadReleasesSlotBeforePublishing(t *testing.T) {
	fc, b := clock.Fake(t0), &box{}
	b.v.Store("minimal")
	gate := make(chan struct{})
	r := NewReloader(b.src, fc, time.Second)
	r.afterPublish = func() { <-gate }
	defer close(gate)
	if r.Current() != Minimal {
		t.Fatal("initial")
	}
	b.v.Store("full")
	fc.Advance(time.Second)
	if r.Current() != Full || b.n.Load() != 2 {
		t.Fatalf("second refresh skipped while the first goroutine was still finishing (reads=%d)", b.n.Load())
	}
}
