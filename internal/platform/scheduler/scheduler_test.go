package scheduler

import (
	"context"
	"errors"
	"sync"
	"sync/atomic"
	"testing"
	"time"

	"github.com/manish96170/draqen-api/internal/platform/clock"
	"github.com/manish96170/draqen-api/internal/platform/db"
)

func reset(t *testing.T) {
	t.Helper()
	ResetForTest()
	t.Cleanup(func() { Bind(nil); leadFn = lead; pollEvery = time.Second })
}

func noop(context.Context, time.Time) error { return nil }

func TestRegisterRejectsBadAndDuplicateTicks(t *testing.T) {
	reset(t)
	for _, bad := range []Tick{{}, {Name: "Tick", Cadence: time.Minute, Run: noop}, {Name: "tick-a", Cadence: time.Millisecond, Run: noop}, {Name: "tick-a", Cadence: time.Minute}} {
		func() {
			defer func() {
				if r := recover(); r == nil {
					t.Errorf("Register(%+v) did not panic", bad)
				}
			}()
			Register(bad)
		}()
	}
	Register(Tick{Name: "tick-a", Cadence: time.Minute, Run: noop})
	defer func() {
		if recover() == nil {
			t.Fatal("duplicate did not panic")
		}
	}()
	Register(Tick{Name: "tick-a", Cadence: time.Minute, Run: noop})
}

func TestHandleMapsNamesAndFailsClosed(t *testing.T) {
	reset(t)
	Register(Tick{Name: "tick-a", Cadence: time.Minute, Run: noop})
	now := time.Date(2026, 1, 1, 10, 0, 30, 0, time.UTC)
	ctx := clock.WithContext(context.Background(), clock.Fake(now))
	var got []time.Time
	leadFn = func(_ context.Context, _ db.DB, tk Tick, slot time.Time) (bool, error) {
		got = append(got, slot)
		return true, nil
	}
	if err := Handle(ctx, "tick-a", now); !errors.Is(err, ErrNotBound) {
		t.Fatalf("unbound: %v", err)
	}
	Bind(fakeDB{})
	if err := Handle(ctx, "nope", now); !errors.Is(err, ErrUnknownTick) {
		t.Fatalf("unknown: %v", err)
	}
	for _, due := range []time.Time{{}, now.Add(2 * time.Minute)} {
		if err := Handle(ctx, "tick-a", due); !errors.Is(err, ErrBadDue) {
			t.Fatalf("due %v: %v", due, err)
		}
	}
	if err := Handle(ctx, "tick-a", now); err != nil || len(got) != 1 || !got[0].Equal(now.Truncate(time.Minute)) {
		t.Fatalf("slot %v err %v", got, err)
	}
	if err := Handle(ctx, "tick-a", now.Add(10*time.Second)); err != nil || !got[1].Equal(got[0]) {
		t.Fatalf("a jittered redelivery must map to the same slot: %v", got)
	}
}

func TestRunNeedsTicksAndDatabase(t *testing.T) {
	reset(t)
	if err := Run(context.Background(), nil); !errors.Is(err, ErrNotBound) {
		t.Fatal(err)
	}
	if err := Run(context.Background(), fakeDB{}); !errors.Is(err, ErrNoTicks) {
		t.Fatal(err)
	}
}

// A failing tick does not stop a healthy one, and each slot fires once per instance.
func TestFailedTickNeverBlocksOthers(t *testing.T) {
	reset(t)
	pollEvery = 2 * time.Millisecond
	fc := clock.Fake(time.Date(2026, 1, 1, 10, 0, 0, 0, time.UTC))
	var mu2 sync.Mutex
	runs := map[string]int{}
	leadFn = func(_ context.Context, _ db.DB, tk Tick, _ time.Time) (bool, error) {
		mu2.Lock()
		runs[tk.Name]++
		mu2.Unlock()
		if tk.Name == "tick-bad" {
			return false, errors.New("injected")
		}
		return true, nil
	}
	for _, n := range []string{"tick-bad", "tick-good"} {
		Register(Tick{Name: n, Cadence: time.Minute, Run: noop})
	}
	ctx, cancel := context.WithCancel(clock.WithContext(context.Background(), fc))
	var done atomic.Bool
	go func() { _ = Run(ctx, fakeDB{}); done.Store(true) }()
	for i := 0; i < 3; i++ {
		time.Sleep(60 * time.Millisecond)
		fc.Advance(time.Minute)
	}
	time.Sleep(60 * time.Millisecond)
	cancel()
	for i := 0; !done.Load() && i < 200; i++ {
		time.Sleep(5 * time.Millisecond)
	}
	mu2.Lock()
	defer mu2.Unlock()
	if !done.Load() || runs["tick-good"] != 4 || runs["tick-bad"] != 4 {
		t.Fatalf("done=%v runs=%v (want 4 slots each)", done.Load(), runs)
	}
}

func TestRegisterPlatformFailsClosed(t *testing.T) {
	reset(t)
	if RegisterPlatform(fakeDB{}, PlatformDeps{}) == nil || RegisterPlatform(nil, PlatformDeps{Outbox: func(context.Context) error { return nil }}) == nil {
		t.Fatal("missing outbox sweep or database must be refused")
	}
	if err := RegisterPlatform(fakeDB{}, PlatformDeps{Outbox: func(context.Context) error { return nil }}); err != nil {
		t.Fatal(err)
	}
	if _, ok := lookup(TickJobs); ok {
		t.Fatal("container mode must not register tick-jobs")
	}
	if _, ok := lookup(TickOutbox); !ok {
		t.Fatal("tick-outbox missing")
	}
}

type fakeDB struct{}

func (fakeDB) WithTx(context.Context, db.TxOptions, func(context.Context, db.Tx) error) error {
	return errors.New("fakeDB: no SQL")
}
func (fakeDB) Read(context.Context, func(context.Context, db.Querier) error) error { return nil }
func (fakeDB) Prober() db.Prober                                                   { return nil }
func (fakeDB) Close()                                                              {}
