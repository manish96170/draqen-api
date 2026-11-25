//go:build dbtest

package usage_test

import (
	"context"
	"errors"
	"sync"
	"sync/atomic"
	"testing"
	"time"

	"github.com/google/uuid"

	"github.com/manish96170/draqen-api/internal/platform/clock"
	"github.com/manish96170/draqen-api/internal/platform/db"
	"github.com/manish96170/draqen-api/internal/platform/events"
	"github.com/manish96170/draqen-api/internal/platform/usage"
)

type recNotify struct{ n atomic.Int64 }

func (r *recNotify) Crossed(context.Context, usage.Crossing) error { r.n.Add(1); return nil }

// R2-B06: a PgSink without crossings must leave thresholds to the Notifier.
func TestDefaultPgSinkUsesTheNotifier(t *testing.T) {
	s, _, _ := newPgSink(t)
	n := &recNotify{}
	m, err := usage.New(usage.Deps{Sink: s, Clock: clock.Fake(t0), Limits: limit100{}, Notify: n})
	if err != nil {
		t.Fatal(err)
	}
	m.Add(bg, wsA, "rule_evaluations", "", 85)
	if err := m.Flush(bg); err != nil {
		t.Fatal(err)
	}
	if n.n.Load() != 1 {
		t.Fatalf("notifier called %d times, want 1 (80%% warning)", n.n.Load())
	}
}

// errLimits is an entitlement source whose read fails (the engine reports (0, true) for that).
type errLimits struct{ limit100 }

func (errLimits) Limit(context.Context, uuid.UUID, string) (int64, bool) { return 0, true }
func (errLimits) LimitChecked(context.Context, uuid.UUID, string) (int64, bool, error) {
	return 0, true, errBoom
}

// R2-B04: an unreadable limit must fail the flush (rows kept) instead of committing the counters with no retry record.
func TestUnreadableLimitDoesNotLoseTheCrossing(t *testing.T) {
	s, d, _ := newCrossSink(t)
	m, err := usage.New(usage.Deps{Sink: s, Clock: clock.Fake(t0), Limits: errLimits{}})
	if err != nil {
		t.Fatal(err)
	}
	m.Add(bg, wsA, "rule_evaluations", "", 100)
	if m.Flush(evCtx()) == nil {
		t.Fatal("a flush with an unreadable limit committed without any crossing")
	}
	want(t, d, wsA, "usage_counters", 0)
}

// R2-B05: the exact path must stage crossings.
func TestExactPathStagesCrossings(t *testing.T) {
	s, d, _ := newCrossSink(t)
	m := meterFor(t, s)
	plan, err := m.PlanRules(bg, wsA)
	if err != nil {
		t.Fatal(err)
	}
	dbh := mustOpen(t, d)
	rid := uuid.New()
	boom := errBoom
	err = dbh.WithTx(events.WithDeps(bg, evDeps()), db.TxOptions{Workspace: wsA}, func(ctx context.Context, tx db.Tx) error {
		if err := usage.AddRulesInTx(ctx, tx, wsA, map[uuid.UUID]int64{rid: 85}, plan); err != nil {
			return err
		}
		return boom
	})
	if err != boom {
		t.Fatal(err)
	}
	want(t, d, wsA, "usage_events", 0) // rollback removes counts, crossing rows and events together
	want(t, d, wsA, "outbox", 0)
	for _, n := range []int64{85, 15, 15} { // the third batch is a redelivery-sized no-op for the events: each step is announced once
		err = dbh.WithTx(events.WithDeps(bg, evDeps()), db.TxOptions{Workspace: wsA}, func(ctx context.Context, tx db.Tx) error {
			return usage.AddRulesInTx(ctx, tx, wsA, map[uuid.UUID]int64{rid: n}, plan)
		})
		if err != nil {
			t.Fatal(err)
		}
	}
	want(t, d, wsA, "usage_events", 3)
	want(t, d, wsA, "outbox", 3)
	want(t, d, wsA, "audit_log WHERE action = 'usage.limit_reached'", 1)
}

// pausedTotal stops Total after it read, so a flush can commit before the reader combines its result with the buffer.
type pausedTotal struct {
	*usage.PgSink
	read, resume chan struct{}
	once         sync.Once
}

func (p *pausedTotal) Total(ctx context.Context, ws uuid.UUID, per time.Time, metric, dim string) (int64, error) {
	v, err := p.PgSink.Total(ctx, ws, per, metric, dim)
	p.once.Do(func() { close(p.read); <-p.resume })
	return v, err
}

// R2-B08: a read that started before a flush must not report the pre-flush total with the post-flush (empty) buffer.
func TestUsedDuringAFlushIsNotAnUndercount(t *testing.T) {
	s, _, _ := newPgSink(t)
	p := &pausedTotal{PgSink: s, read: make(chan struct{}), resume: make(chan struct{})}
	m, err := usage.New(usage.Deps{Sink: p, Clock: clock.Fake(t0), Limits: noLimits{}, Notify: noNotify{}})
	if err != nil {
		t.Fatal(err)
	}
	m.Add(bg, wsA, "emails_sent", "", 5)
	got := make(chan int64, 1)
	go func() { v, _ := m.UsedChecked(bg, wsA, "emails_sent", ""); got <- v }()
	<-p.read
	if err := m.Flush(bg); err != nil {
		t.Fatal(err)
	}
	close(p.resume)
	if v := <-got; v != 5 {
		t.Fatalf("read during a flush returned %d, want 5", v)
	}
}

// R2-M01: a batch older than the receipt retention can no longer be recognised, so it is refused, never counted again.
func TestExpiredBatchIsRefusedNotDoubleCounted(t *testing.T) {
	s, _, _ := newPgSink(t)
	old := uuid.UUID{}
	ms := uint64(time.Now().Add(-40 * 24 * time.Hour).UnixMilli())
	for i := 0; i < 6; i++ {
		old[i] = byte(ms >> (8 * (5 - i)))
	}
	old[6], old[8] = 0x70, 0x80
	err := s.Upsert(bg, []usage.Row{row(wsA, "emails_sent", "", "counter", 7, old.String())})
	if !errors.Is(err, usage.ErrBatchExpired) {
		t.Fatalf("want ErrBatchExpired, got %v", err)
	}
	if total(t, s, wsA, "emails_sent", "") != 0 {
		t.Fatal("an expired batch was counted")
	}
}
