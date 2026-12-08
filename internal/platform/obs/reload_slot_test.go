package obs

import (
	"context"
	"testing"
	"time"

	"github.com/manish96170/draqen-api/internal/platform/clock"
)

func TestReloadReleasesSlotBeforeReturning(t *testing.T) {
	fc, b := clock.Fake(t0), &box{}
	b.v.Store("minimal")
	r := NewReloader(b.src, fc, time.Second)
	r.Current()
	if r.inflight.Load() {
		t.Fatal("slot still busy after a completed refresh: the next refresh would be skipped")
	}
	p := NewReloader(func(context.Context) (string, error) { panic("x") }, fc, time.Second)
	p.Current()
	if p.inflight.Load() {
		t.Fatal("slot still busy after a panicking source")
	}
}
