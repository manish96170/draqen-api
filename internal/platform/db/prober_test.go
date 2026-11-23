package db

import (
	"context"
	"testing"
	"time"

	"github.com/manish96170/draqen-api/internal/platform/clock"
)

func TestProbeReportsModePoolAndVersion(t *testing.T) {
	d, _ := newImpl(ModeRDSProxy, ProfileAPI, &fakePool{}, nil)
	st := d.Prober().Probe(context.Background())
	if !st.Reachable || st.Mode != ModeRDSProxy || st.PoolIdle != 1 || st.PoolInUse != 2 || st.PoolMax != 5 || st.ServerVersion != "16.2" || st.Replica {
		t.Fatalf("%+v", st)
	}
	if st.MigrationHead == nil {
		t.Fatal("MigrationHead is never nil")
	}
}

func TestProbeUnreachableIsAStatusNotAnError(t *testing.T) {
	d, _ := newImpl(ModeNeon, ProfileAPI, &fakePool{roleErr: errBoom}, nil)
	st := d.Prober().Probe(context.Background())
	if st.Reachable || st.Mode != ModeNeon || st.PoolMax != 5 {
		t.Fatalf("%+v", st)
	}
}

type tickClock struct {
	clock.Clock
	t time.Time
}

func (c *tickClock) Now() time.Time { c.t = c.t.Add(7 * time.Millisecond); return c.t }

func TestProbeLatencyUsesTheInjectedClock(t *testing.T) {
	d, _ := newImpl(ModeNeon, ProfileAPI, &fakePool{}, nil)
	d.clk = &tickClock{t: time.Unix(0, 0)}
	if st := d.Prober().Probe(context.Background()); st.LatencyMS != 7 {
		t.Fatalf("%d", st.LatencyMS)
	}
}
