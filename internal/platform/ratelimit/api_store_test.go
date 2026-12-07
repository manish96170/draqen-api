package ratelimit_test

import (
	"context"
	"errors"
	"math"
	"sync"
	"testing"
	"time"

	"github.com/google/uuid"

	"github.com/manish96170/draqen-api/internal/platform/clock"
	"github.com/manish96170/draqen-api/internal/platform/db"
	"github.com/manish96170/draqen-api/internal/platform/ratelimit"
)

var (
	apiT0 = time.Date(2026, 1, 1, 10, 0, 0, 0, time.UTC)
	apiWS = uuid.MustParse("00000000-0000-4000-8000-00000000000a")
)

func apiKey(id string) ratelimit.BucketKey {
	return ratelimit.BucketKey{Workspace: apiWS, Kind: "user", ID: id, Dim: "requests"}
}

func apiMerge(t *testing.T, s *ratelimit.APIStore, d ratelimit.Delta) ratelimit.Merged {
	t.Helper()
	m, err := s.Merge(context.Background(), []ratelimit.Delta{d})
	if err != nil || len(m) != 1 {
		t.Fatalf("merge: %v %v", m, err)
	}
	return m[0]
}

func TestAPIStoreWindowAndRefill(t *testing.T) {
	clk := clock.Fake(apiT0)
	s := ratelimit.NewAPIStore(ratelimit.WithAPIClock(clk))
	k := apiKey("u")
	if m := apiMerge(t, s, ratelimit.Delta{Key: k, Capacity: 3600}); m.Level != 0 || !m.At.Equal(apiT0) {
		t.Fatalf("a read of an absent bucket is level 0 at now: %+v", m)
	}
	apiMerge(t, s, ratelimit.Delta{Key: k, Cost: 100, Capacity: 3600})
	clk.Set(apiT0.Add(40 * time.Second)) // leak = capacity/3600 = 1 per second
	if m := apiMerge(t, s, ratelimit.Delta{Key: k, Capacity: 3600}); math.Abs(m.Level-60) > 1e-9 {
		t.Fatalf("a read leaks 40 of 100: %+v", m)
	}
	if m := apiMerge(t, s, ratelimit.Delta{Key: k, Cost: -1000, Capacity: 3600}); m.Level != 0 {
		t.Fatalf("a refund never takes the level below 0: %+v", m)
	}
	clk.Set(apiT0.Add(40 * time.Second))
	for i := 0; i < 1100; i++ {
		apiMerge(t, s, ratelimit.Delta{Key: k, Cost: 1e9, Capacity: 1e9})
	}
	if m := apiMerge(t, s, ratelimit.Delta{Key: k, Capacity: 1e9}); m.Level != 1e12 {
		t.Fatalf("level is clamped at 1e12: %+v", m)
	}
	clk.Set(apiT0)
	if m := apiMerge(t, s, ratelimit.Delta{Key: k, Cost: 1, Capacity: 3600}); m.At.Before(apiT0.Add(40 * time.Second)) {
		t.Fatalf("the bucket time never moves back: %+v", m)
	}
}

func TestAPIStoreReplayAndInput(t *testing.T) {
	s := ratelimit.NewAPIStore(ratelimit.WithAPIClock(clock.Fake(apiT0)))
	k := apiKey("u")
	d := ratelimit.Delta{Key: k, Cost: 5, Capacity: 100, Batch: "b1"}
	apiMerge(t, s, d)
	if m := apiMerge(t, s, d); m.Level != 5 {
		t.Fatalf("a replayed batch counts once: %+v", m)
	}
	if m := apiMerge(t, s, ratelimit.Delta{Key: apiKey("v"), Capacity: 100, Batch: "b1"}); m.Level != 0 {
		t.Fatalf("the same batch on another bucket is a new receipt: %+v", m)
	}
	for _, bad := range []ratelimit.Delta{
		{Key: ratelimit.BucketKey{Workspace: apiWS, Kind: "nope", ID: "u", Dim: "r"}, Capacity: 1},
		{Key: k, Capacity: 0}, {Key: k, Capacity: 1, Cost: math.NaN()}, {Key: k, Capacity: 1e10},
	} {
		if _, err := s.Merge(context.Background(), []ratelimit.Delta{d, bad}); !errors.Is(err, ratelimit.ErrInvalid) {
			t.Fatalf("%+v: want ErrInvalid, got %v", bad, err)
		}
	}
	if m := apiMerge(t, s, ratelimit.Delta{Key: k, Capacity: 100}); m.Level != 5 {
		t.Fatalf("a refused call applied nothing: %+v", m)
	}
	ctx, cancel := context.WithCancel(context.Background())
	cancel()
	if _, err := s.Merge(ctx, []ratelimit.Delta{d}); !errors.Is(err, context.Canceled) {
		t.Fatalf("cancelled context: %v", err)
	}
}

func TestAPIStoreConcurrentMergeLosesNothing(t *testing.T) {
	s := ratelimit.NewAPIStore(ratelimit.WithAPIClock(clock.Fake(apiT0)))
	var wg sync.WaitGroup
	for i := 0; i < 64; i++ {
		wg.Add(1)
		go func() {
			defer wg.Done()
			apiMerge(t, s, ratelimit.Delta{Key: apiKey("hot"), Cost: 1, Capacity: 1000})
		}()
	}
	wg.Wait()
	if m := apiMerge(t, s, ratelimit.Delta{Key: apiKey("hot"), Capacity: 1000}); m.Level != 64 {
		t.Fatalf("64 concurrent merges of 1: %+v", m)
	}
}

func TestAPIStoreUsageNeedsTheRequestTransaction(t *testing.T) {
	s := ratelimit.NewAPIStore()
	row := ratelimit.UsageRow{Workspace: apiWS, Hour: apiT0, CredKind: "api_key", Endpoint: "GET /x", Requests: 1}
	q := db.QuerierOfTx(nil)
	for name, ctx := range map[string]context.Context{
		"none":      context.Background(),
		"read-only": db.WithTxInfo(context.Background(), db.TxInfo{Workspace: apiWS, Q: q}),
		"system":    db.WithTxInfo(context.Background(), db.TxInfo{Q: q, Writes: true}),
		"no-q":      db.WithTxInfo(context.Background(), db.TxInfo{Workspace: apiWS, Writes: true}),
	} {
		if err := s.AddUsage(ctx, []ratelimit.UsageRow{row}); !errors.Is(err, ratelimit.ErrOutsideTx) {
			t.Errorf("%s: want ErrOutsideTx, got %v", name, err)
		}
	}
	other := db.WithTxInfo(context.Background(), db.TxInfo{Workspace: uuid.New(), Q: q, Writes: true})
	if err := s.AddUsage(other, []ratelimit.UsageRow{row}); !errors.Is(err, ratelimit.ErrInvalid) {
		t.Errorf("foreign workspace: want ErrInvalid, got %v", err)
	}
	if err := s.AddUsage(context.Background(), nil); err != nil {
		t.Errorf("nothing to write needs no transaction: %v", err)
	}
	row.Requests = -1
	if err := s.AddUsage(other, []ratelimit.UsageRow{row}); !errors.Is(err, ratelimit.ErrInvalid) {
		t.Errorf("negative value: %v", err)
	}
}
