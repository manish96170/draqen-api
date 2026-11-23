package testkit

import (
	"context"
	"errors"
	"fmt"
	"slices"
	"sync"
	"sync/atomic"
	"testing"
	"time"

	"github.com/google/uuid"

	"github.com/manish96170/draqen-api/internal/platform/fanout"
	"github.com/manish96170/draqen-api/internal/platform/tenancy"
)

func fanoutResolver(n int) *Resolver {
	r := &Resolver{}
	for i := 0; i < n; i++ {
		r.Put(tenancy.Placement{WorkspaceID: uuid.New(), Slug: fmt.Sprintf("c%03d", i), Status: tenancy.StatusActive})
	}
	return r
}

func TestFanOut200PlacementsParallel8IsBoundedAndCollectsErrors(t *testing.T) {
	r := fanoutResolver(200)
	f := &FanOut{}
	boom := errors.New("boom")
	var n, ran atomic.Int32
	ready := make(chan struct{})
	res := f.ForEach(context.Background(), r, tenancy.ListFilter{}, fanout.Options{Parallel: 8}, func(_ context.Context, p tenancy.Placement) error {
		ran.Add(1)
		if n.Add(1) == 8 {
			close(ready)
		}
		if n.Load() <= 8 {
			<-ready
		}
		if p.Slug == "c010" || p.Slug == "c150" {
			return boom
		}
		return nil
	})
	if len(res) != 200 || ran.Load() != 200 {
		t.Fatal(len(res), ran.Load())
	}
	if f.MaxInFlight() != 8 {
		t.Fatalf("peak=%d want exactly 8", f.MaxInFlight())
	}
	var bad []string
	for i, x := range res {
		if want := fmt.Sprintf("c%03d", i); x.Placement.Slug != want {
			t.Fatalf("order %d: %s", i, x.Placement.Slug)
		}
		if x.Err != nil {
			bad = append(bad, x.Placement.Slug)
		}
	}
	if !slices.Equal(bad, []string{"c010", "c150"}) || !errors.Is(res[10].Err, boom) {
		t.Fatal(bad)
	}
}

func TestFanOutDefaultParallelAndOptionsRecorded(t *testing.T) {
	f := &FanOut{}
	o := fanout.Options{PerPlacementTimeout: time.Second, SkipIdleFor: time.Hour}
	var cur, peak atomic.Int32
	f.ForEach(context.Background(), fanoutResolver(64), tenancy.ListFilter{}, o, func(context.Context, tenancy.Placement) error {
		c := cur.Add(1)
		for p := peak.Load(); c > p && !peak.CompareAndSwap(p, c); p = peak.Load() {
		}
		time.Sleep(time.Millisecond)
		cur.Add(-1)
		return nil
	})
	if peak.Load() > fanout.DefaultParallel || f.MaxInFlight() > fanout.DefaultParallel {
		t.Fatal(peak.Load(), f.MaxInFlight())
	}
	if got := f.Calls(); len(got) != 1 || got[0] != o {
		t.Fatal(got)
	}
}

func TestFanOutIdleSkipUsesHintOnly(t *testing.T) {
	r := fanoutResolver(3)
	all, _ := r.List(context.Background(), tenancy.ListFilter{})
	now := time.Unix(1_000_000, 0)
	f := &FanOut{Now: func() time.Time { return now }}
	f.SetActive(all[0].WorkspaceID, now.Add(-2*time.Hour)) // idle
	f.SetActive(all[1].WorkspaceID, now.Add(-time.Minute)) // recent; all[2] has no hint
	res := f.ForEach(context.Background(), r, tenancy.ListFilter{}, fanout.Options{SkipIdleFor: time.Hour}, func(context.Context, tenancy.Placement) error { return nil })
	if res[0].Skipped != fanout.SkipIdle || res[1].Skipped != fanout.SkipNone || res[2].Skipped != fanout.SkipNone {
		t.Fatal(res)
	}
	res = f.ForEach(context.Background(), r, tenancy.ListFilter{}, fanout.Options{}, func(context.Context, tenancy.Placement) error { return nil })
	if res[0].Skipped != fanout.SkipNone {
		t.Fatal("full sweep must ignore the hint", res[0])
	}
}

func TestFanOutCancellationMarksRemainingAndDoesNotRunFn(t *testing.T) {
	ctx, cancel := context.WithCancel(context.Background())
	var ran atomic.Int32
	f := &FanOut{}
	res := f.ForEach(ctx, fanoutResolver(50), tenancy.ListFilter{}, fanout.Options{Parallel: 1}, func(context.Context, tenancy.Placement) error {
		if ran.Add(1) == 5 {
			cancel()
		}
		return nil
	})
	if len(res) != 50 || ran.Load() != 5 {
		t.Fatal(len(res), ran.Load())
	}
	for i, x := range res {
		if i >= 5 && (x.Skipped != fanout.SkipCanceled || !errors.Is(x.Err, context.Canceled)) {
			t.Fatal(i, x)
		}
	}
}

func TestFanOutListErrorAndDurationAndAliasing(t *testing.T) {
	f := &FanOut{}
	res := f.ForEach(context.Background(), failingList{}, tenancy.ListFilter{}, fanout.Options{}, nil)
	if len(res) != 1 || !errors.Is(res[0].Err, errList) {
		t.Fatal(res)
	}
	r := &Resolver{}
	r.Put(tenancy.Placement{WorkspaceID: uuid.New(), Slug: "a", Limits: tenancy.Limits{KillSwitches: map[string]bool{"ai": true}}})
	var mu sync.Mutex
	tick := time.Unix(0, 0)
	f = &FanOut{Now: func() time.Time { mu.Lock(); defer mu.Unlock(); tick = tick.Add(time.Millisecond); return tick }}
	res = f.ForEach(context.Background(), r, tenancy.ListFilter{}, fanout.Options{}, func(_ context.Context, p tenancy.Placement) error {
		p.Limits.KillSwitches["ai"] = false
		return nil
	})
	if res[0].Duration <= 0 || !res[0].Placement.Limits.KillSwitches["ai"] {
		t.Fatal(res[0])
	}
	if got, _ := r.Resolve(context.Background(), res[0].Placement.WorkspaceID); !got.Limits.KillSwitches["ai"] {
		t.Fatal("resolver state aliased")
	}
}

var errList = errors.New("list failed")

type failingList struct{ tenancy.Resolver }

func (failingList) List(context.Context, tenancy.ListFilter) ([]tenancy.Placement, error) {
	return nil, errList
}
