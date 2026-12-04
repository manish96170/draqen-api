//go:build dbtest

package ratelimit_test

import (
	"errors"
	"fmt"
	"testing"
	"time"

	"github.com/manish96170/draqen-api/internal/platform/clock"
	"github.com/manish96170/draqen-api/internal/platform/ids"
	"github.com/manish96170/draqen-api/internal/platform/ratelimit"
)

// U97-01: the reservation's room is computed with the capacity it asks for. A bucket stored with a large capacity (fast leak) and then
// reserved with a small one must never end above that small capacity.
func TestReserveWithLoweredCapacityNeverExceedsIt(t *testing.T) {
	e := startPG(t)
	s, _ := e.store(t)
	k := key(wsA, "lowered")
	if _, err := s.Merge(bg, []ratelimit.Delta{{Key: k, Cost: 900, Capacity: 360000}}); err != nil {
		t.Fatal(err)
	}
	e.exec(t, `UPDATE rate_limit_buckets SET updated_at = now() - interval '5 seconds' WHERE subject_id = $1`, "w:"+wsA.String()+":lowered")
	r, err := s.Reserve(bg, []ratelimit.Reservation{{Key: k, Want: 1000, Capacity: 1000}})
	if err != nil || r[0].Level > 1000.01 {
		t.Fatalf("reserved above the requested capacity: %+v %v", r, err)
	}
}

// U97-03: a replay is recognised per batch and bucket, whatever the grouping of the call (subset, superset, regrouped, concurrent).
func TestReplayWithAnotherGroupingCountsOnce(t *testing.T) {
	e := startPG(t)
	s, _ := e.store(t)
	ds := three("regroup")
	if _, err := s.Merge(bg, ds); err != nil {
		t.Fatal(err)
	}
	e.ahead(t)
	extra := ratelimit.Delta{Key: key(wsB, "4"), Cost: 7, Capacity: 1e6, Batch: "regroup"}
	for _, call := range [][]ratelimit.Delta{ds[:2], ds[2:], append(append([]ratelimit.Delta{}, ds...), extra), {ds[1]}} {
		if _, err := s.Merge(bg, call); err != nil {
			t.Fatal(err)
		}
	}
	noErr(t, parallel(12, func(i int) error { _, err := s.Merge(bg, ds[i%3:]); return err }))
	e.ahead(t)
	for i, want := range []float64{1, 2, 3} {
		if got := e.level(t, s, ds[i].Key); got != want {
			t.Fatalf("bucket %d charged %v, want %v", i, got, want)
		}
	}
	if got := e.level(t, s, extra.Key); got != 7 {
		t.Fatalf("the new bucket of the superset: %v, want 7", got)
	}
}

// U97-04: an opaque batch id and a UUIDv7 dated slightly ahead (inside the skew) dedupe for as long as the receipt exists, however old it is.
func TestOpaqueAndFutureBatchesDedupeAfterAging(t *testing.T) {
	e := startPG(t)
	s, _ := e.store(t)
	for i, b := range []string{"opaque", ids.NewAt(time.Now().Add(ratelimit.MaxClockSkew / 2)).String()} {
		d := []ratelimit.Delta{{Key: key(wsA, fmt.Sprint("aged", i)), Cost: 4, Capacity: 1e6, Batch: b}}
		if _, err := s.Merge(bg, d); err != nil {
			t.Fatal(err)
		}
		e.ahead(t)
		e.exec(t, `UPDATE consumer_inbox SET processed_at = now() - interval '25 hours' WHERE consumer = 'ratelimit.merge'`)
		if _, err := s.Merge(bg, d); err != nil {
			t.Fatal(err)
		}
		if got := e.level(t, s, d[0].Key); got != 4 {
			t.Fatalf("batch %d replayed after its receipt aged: %v, want 4", i, got)
		}
	}
}

// U97-05: a batch the store cannot resolve any more is dropped and counted; it never blocks the work behind it.
func TestExpiredBatchDoesNotWedgeTheEngine(t *testing.T) {
	e := startPG(t)
	_, fp := e.store(t)
	fake := clock.Fake(time.Now())
	s, err := ratelimit.NewPgStore(fp, ratelimit.WithPgClock(fake))
	if err != nil {
		t.Fatal(err)
	}
	en, err := ratelimit.New(ratelimit.Config{Store: s, Metrics: noMetrics{}, FlushAfter: 1 << 30, StoreTimeout: 10 * time.Second})
	if err != nil {
		t.Fatal(err)
	}
	ev := func(ep string) ratelimit.UsageEvent {
		return ratelimit.UsageEvent{Workspace: wsA, CredKind: "api_key", CredID: wsB, Endpoint: ep, Cost: 1, Status: 200}
	}
	en.Record(ev("GET /stale"))
	fp.set(false, true)
	if err := en.Flush(bg); !errors.Is(err, errBoom) {
		t.Fatalf("outage: %v", err)
	}
	fake.Advance(24 * time.Hour)
	if err := en.Flush(bg); err != nil {
		t.Fatalf("the expired retry must be resolved, not repeated: %v", err)
	}
	fake.Set(time.Now())
	en.Record(ev("GET /later"))
	if err := en.Flush(bg); err != nil {
		t.Fatal(err)
	}
	if r := usageRows(t, e); len(r) != 1 || r[0].Endpoint != "GET /later" {
		t.Fatalf("rows after recovery: %+v", r)
	}
}
