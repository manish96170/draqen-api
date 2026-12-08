package scheduler

import (
	"context"
	"errors"
	"sync/atomic"
	"testing"
	"time"

	"github.com/manish96170/draqen-api/internal/platform/clock"
	"github.com/manish96170/draqen-api/internal/platform/db"
)

func noop(context.Context, time.Time) error { return nil }

func build(t *testing.T, ts ...Tick) *Scheduler {
	t.Helper()
	s, err := New(fakeDB{}, ts...)
	if err != nil {
		t.Fatal(err)
	}
	s.gate = func(context.Context, db.DB, bool) error { return nil }
	return s
}

func TestNewRejectsBadDuplicateAndEmpty(t *testing.T) {
	for _, bad := range []Tick{{}, {Name: "Tick", Cadence: time.Minute, Run: noop}, {Name: "tick-a", Cadence: time.Millisecond, Run: noop}, {Name: "tick-a", Cadence: time.Minute}} {
		if _, err := New(fakeDB{}, bad); !errors.Is(err, ErrBadTick) {
			t.Errorf("New(%+v) = %v", bad, err)
		}
	}
	a := Tick{Name: "tick-a", Cadence: time.Minute, Run: noop}
	if _, err := New(fakeDB{}, a, a); !errors.Is(err, ErrBadTick) {
		t.Errorf("duplicate: %v", err)
	}
	if _, err := New(nil, a); !errors.Is(err, ErrNotBound) {
		t.Errorf("nil db: %v", err)
	}
	if _, err := New(fakeDB{}); !errors.Is(err, ErrNoTicks) {
		t.Errorf("no ticks: %v", err)
	}
}

func TestHandleMapsNamesAndFailsClosed(t *testing.T) {
	s := build(t, Tick{Name: "tick-a", Cadence: time.Minute, Run: noop})
	now := time.Date(2026, 1, 1, 10, 0, 30, 0, time.UTC)
	ctx := clock.WithContext(context.Background(), clock.Fake(now))
	var got []time.Time
	s.lead = func(_ context.Context, _ Tick, slot time.Time) (bool, error) {
		got = append(got, slot)
		return true, nil
	}
	if err := s.Handle(ctx, "nope", now); !errors.Is(err, ErrUnknownTick) {
		t.Fatalf("unknown: %v", err)
	}
	for _, due := range []time.Time{{}, now.Add(2 * time.Minute), now.Add(-replayHorizon - time.Hour)} {
		if err := s.Handle(ctx, "tick-a", due); !errors.Is(err, ErrBadDue) {
			t.Fatalf("due %v: %v", due, err)
		}
	}
	if err := s.Handle(ctx, "tick-a", now); err != nil || len(got) != 1 || !got[0].Equal(now.Truncate(time.Minute)) {
		t.Fatalf("slot %v err %v", got, err)
	}
	if err := s.Handle(ctx, "tick-a", now.Add(10*time.Second)); err != nil || !got[1].Equal(got[0]) {
		t.Fatalf("a jittered redelivery must map to the same slot: %v", got)
	}
}

func TestGateRefusalStopsHandleAndRun(t *testing.T) {
	s := build(t, Tick{Name: "tick-a", Cadence: time.Minute, Run: noop})
	s.gate = func(context.Context, db.DB, bool) error { return ErrNotActivated }
	var led atomic.Int64
	s.lead = func(context.Context, Tick, time.Time) (bool, error) { led.Add(1); return true, nil }
	ctx := clock.WithContext(context.Background(), clock.Fake(time.Date(2026, 1, 1, 10, 0, 0, 0, time.UTC)))
	if err := s.Handle(ctx, "tick-a", clock.From(ctx).Now()); !errors.Is(err, ErrNotActivated) {
		t.Fatalf("handle: %v", err)
	}
	if err := s.Run(ctx); !errors.Is(err, ErrNotActivated) || led.Load() != 0 {
		t.Fatalf("run: %v led=%d", err, led.Load())
	}
}

func TestSlotWeeklyIsSundayAnchored(t *testing.T) {
	wk := Tick{Name: "tick-w", Cadence: 7 * 24 * time.Hour}
	for _, due := range []time.Time{time.Date(2026, 11, 25, 12, 0, 0, 0, time.UTC), time.Date(2026, 11, 22, 0, 0, 0, 0, time.UTC), time.Date(2026, 11, 28, 23, 50, 0, 0, time.UTC)} {
		if got := slotOf(wk, due); got.Weekday() != time.Sunday || got.Hour() != 0 || got.After(due) || due.Sub(got) >= wk.Cadence {
			t.Errorf("slot of %v = %v", due, got)
		}
	}
	if got := slotOf(Tick{Cadence: time.Minute}, time.Date(2026, 1, 1, 10, 0, 30, 0, time.FixedZone("x", 3600))); !got.Equal(time.Date(2026, 1, 1, 9, 0, 0, 0, time.UTC)) {
		t.Errorf("minute slot %v", got)
	}
}

// A tick that returns nil after its budget expired must not be recorded as run.
func TestLateReturnIsNotSuccess(t *testing.T) {
	s := build(t, Tick{Name: "tick-a", Cadence: time.Minute, Run: noop})
	ctx, cancel := context.WithCancel(context.Background())
	late := Tick{Name: "tick-a", Cadence: time.Minute, Run: func(context.Context, time.Time) error { cancel(); return nil }}
	if err := s.runBounded(ctx, late, time.Time{}); !errors.Is(err, ErrTickTimeout) {
		t.Fatalf("err=%v", err)
	}
	if err := s.runBounded(context.Background(), Tick{Name: "tick-p", Run: func(context.Context, time.Time) error { panic("boom") }}, time.Time{}); err == nil {
		t.Fatal("a panic must be an error")
	}
}

func TestPlatformFailsClosed(t *testing.T) {
	if _, err := Platform(PlatformDeps{}); err == nil {
		t.Fatal("missing outbox sweep must be refused")
	}
	ts, err := Platform(PlatformDeps{Outbox: func(context.Context) error { return nil }})
	if err != nil || len(ts) != 1 || ts[0].Name != TickOutbox {
		t.Fatalf("container mode must not wire tick-jobs: %v %v", ts, err)
	}
	if _, err := Platform(PlatformDeps{Outbox: func(context.Context) error { return nil }, Jobs: func(context.Context, PendingJob) error { return nil }}); err == nil {
		t.Fatal("tick-jobs without a reaper must be refused")
	}
	ts, _ = Platform(PlatformDeps{Outbox: func(context.Context) error { return nil }, Jobs: func(context.Context, PendingJob) error { return nil },
		Reap: func(context.Context) error { return nil }})
	if len(ts) != 3 || ts[2].Name != TickReap {
		t.Fatal("tick-jobs and tick-reap must come together")
	}
	if err := ts[1].Run(context.Background(), time.Time{}); !errors.Is(err, ErrNoTx) {
		t.Fatalf("tick-jobs outside the leader transaction: %v", err)
	}
}

type fakeDB struct{}

func (fakeDB) WithTx(context.Context, db.TxOptions, func(context.Context, db.Tx) error) error {
	return errors.New("fakeDB: no SQL")
}
func (fakeDB) Read(context.Context, func(context.Context, db.Querier) error) error { return nil }
func (fakeDB) Prober() db.Prober                                                   { return nil }
func (fakeDB) Close()                                                              {}
