//go:build dbtest

package ratelimit_test

import (
	"errors"
	"testing"
	"time"

	"github.com/manish96170/draqen-api/internal/platform/clock"
	"github.com/manish96170/draqen-api/internal/platform/ids"
	"github.com/manish96170/draqen-api/internal/platform/ratelimit"
)

// dropReceiptPartitions removes the inbox partition that holds the receipts after moving them 25 hours back: what retention maintenance does.
// The day partition is created here when the migration's fixed run of day partitions does not cover that day, so the receipts really land in a
// droppable partition (not the default one) whatever the date; it fails if the receipts survive the drop, so the test cannot pass vacuously.
func dropReceiptPartitions(t *testing.T, e env) {
	t.Helper()
	e.exec(t, `DO $$ DECLARE d timestamptz := date_trunc('day', now() - interval '25 hours', 'UTC'); p text := 'consumer_inbox_' || to_char(d AT TIME ZONE 'UTC', 'YYYY_MM_DD'); BEGIN
 IF to_regclass(p) IS NULL THEN
  EXECUTE format('CREATE TABLE %I PARTITION OF consumer_inbox FOR VALUES FROM (%L) TO (%L)', p, d, d + interval '1 day');
 END IF;
 UPDATE consumer_inbox SET processed_at = now() - interval '25 hours' WHERE consumer = 'ratelimit.merge';
 IF NOT EXISTS (SELECT 1 FROM consumer_inbox WHERE tableoid = p::regclass AND consumer = 'ratelimit.merge') THEN RAISE EXCEPTION 'no receipt reached partition %', p; END IF;
 EXECUTE format('ALTER TABLE consumer_inbox DETACH PARTITION %I', p); EXECUTE format('DROP TABLE %I', p);
 IF EXISTS (SELECT 1 FROM consumer_inbox WHERE consumer = 'ratelimit.merge') THEN RAISE EXCEPTION 'receipts survived the drop of %', p; END IF;
END $$`)
}

// R2-02: nothing may be applied twice after the receipt's partition is dropped: an opaque id (no age) is refused, a UUIDv7 is stale by then.
func TestReplayAfterReceiptPartitionDropped(t *testing.T) {
	e := startPG(t)
	s, err := ratelimit.NewPgStore(e.open(t)) // the default: UUIDv7 batch ids only
	if err != nil {
		t.Fatal(err)
	}
	d := []ratelimit.Delta{{Key: key(wsA, "opaque"), Cost: 4, Capacity: 1e6, Batch: "opaque"}}
	if _, err := s.Merge(bg, d); err != nil {
		if !errors.Is(err, ratelimit.ErrInvalid) {
			t.Fatal(err)
		}
		return
	}
	e.ahead(t)
	dropReceiptPartitions(t, e)
	if _, err := s.Merge(bg, d); err != nil {
		t.Fatal(err)
	}
	if got := e.level(t, s, d[0].Key); got != 4 {
		t.Fatalf("opaque batch counted again after its receipt partition was dropped: %v", got)
	}
}

// R2-03: fresh work is never acknowledged without being recorded; the real monotonic generator after a clock step back dates ids ahead.
func TestFreshBatchAfterClockRollbackIsNotLost(t *testing.T) {
	e := startPG(t)
	_, fp := e.store(t)
	clk := clock.Fake(time.Now())
	s, err := ratelimit.NewPgStore(fp, ratelimit.WithPgClock(clk))
	if err != nil {
		t.Fatal(err)
	}
	gen := ids.Seeded(1, clk)
	gen()
	clk.Set(clk.Now().Add(-6 * time.Minute))
	b := gen().String()
	k := key(wsA, "rolled")
	if _, err := s.Merge(bg, []ratelimit.Delta{{Key: k, Cost: 4, Capacity: 1e6, Batch: b}}); err == nil {
		e.ahead(t)
		if got := e.level(t, s, k); got != 4 {
			t.Fatalf("merge acknowledged but level %v", got)
		}
	}
	if err := s.AddUsage(bg, []ratelimit.UsageRow{urow(wsA, time.Now(), 1, 1, b)}); err == nil && len(usageRows(t, e)) != 1 {
		t.Fatal("usage acknowledged but not recorded")
	}
}

// R2-04: the same batch and bucket twice in one call is applied once, not refused with a key violation.
func TestDuplicateBucketInOneBatch(t *testing.T) {
	e := startPG(t)
	s, _ := e.store(t)
	k := key(wsA, "dup2")
	d := ratelimit.Delta{Key: k, Cost: 3, Capacity: 1e6, Batch: "twice"}
	if _, err := s.Merge(bg, []ratelimit.Delta{d, d}); err != nil {
		t.Fatalf("%v", err)
	}
	e.ahead(t)
	if got := e.level(t, s, k); got != 3 {
		t.Fatalf("level %v, want 3 (the duplicate is ignored)", got)
	}
}

// R2-06: Dropped counts acknowledged drops only: a call that fails counts nothing.
func TestDroppedCountsOnlyAcknowledgedCalls(t *testing.T) {
	e := startPG(t)
	_, fp := e.store(t)
	clk := clock.Fake(time.Now())
	reported := 0
	s, _ := ratelimit.NewPgStore(fp, ratelimit.WithPgClock(clk), ratelimit.WithPgOnDrop(func(n int) { reported += n }))
	stale := ids.NewAt(time.Now().Add(-ratelimit.MaxBatchAge - time.Hour)).String()
	bad := ratelimit.Delta{Key: key(wsA, "x"), Cost: 1, Capacity: 0}
	if _, err := s.Merge(bg, []ratelimit.Delta{{Key: key(wsA, "s"), Cost: 1, Capacity: 10, Batch: stale}, bad}); err == nil {
		t.Fatal("invalid delta accepted")
	}
	if n := s.Dropped(); n != 0 {
		t.Fatalf("a failed call counted %d drops", n)
	}
	if _, err := s.Merge(bg, []ratelimit.Delta{{Key: key(wsA, "s"), Cost: 1, Capacity: 10, Batch: stale}}); err != nil || s.Dropped() != 1 || reported != 1 {
		t.Fatalf("%v, dropped %d, reported %d, want 1", err, s.Dropped(), reported)
	}
}

// R2-02: a UUIDv7 batch that was applied and whose receipt partition is then dropped is stale by then (receipts live 24 hours, ids 23 plus 55
// minutes at most), so a replay is dropped, never applied twice.
func TestReplayOfAFutureDatedBatchAfterPartitionDropIsStale(t *testing.T) {
	e := startPG(t)
	_, fp := e.store(t)
	clk := clock.Fake(time.Now())
	s, _ := ratelimit.NewPgStore(fp, ratelimit.WithPgClock(clk))
	b := ids.NewAt(clk.Now().Add(ratelimit.MaxClockSkew - time.Minute)).String()
	d := []ratelimit.Delta{{Key: key(wsA, "late"), Cost: 4, Capacity: 1e6, Batch: b}}
	if _, err := s.Merge(bg, d); err != nil {
		t.Fatal(err)
	}
	e.ahead(t)
	dropReceiptPartitions(t, e)
	clk.Advance(25 * time.Hour)
	if _, err := s.Merge(bg, d); err != nil || s.Dropped() != 1 {
		t.Fatalf("%v, dropped %d", err, s.Dropped())
	}
	if got := e.level(t, s, d[0].Key); got != 4 {
		t.Fatalf("level %v, want 4", got)
	}
}

// A batch dated beyond the skew is applied (never held back) and counted as skewed once acknowledged; its replay applies nothing.
func TestSkewedBatchIsAppliedOnceAndReported(t *testing.T) {
	e := startPG(t)
	_, fp := e.store(t)
	clk := clock.Fake(time.Now())
	reported := 0
	s, _ := ratelimit.NewPgStore(fp, ratelimit.WithPgClock(clk), ratelimit.WithPgOnSkew(func(n int) { reported += n }))
	d := []ratelimit.Delta{{Key: key(wsA, "ahead"), Cost: 2, Capacity: 1e6, Batch: ids.NewAt(clk.Now().Add(2 * time.Hour)).String()}}
	for i := 0; i < 2; i++ {
		if _, err := s.Merge(bg, d); err != nil {
			t.Fatal(err)
		}
	}
	e.ahead(t)
	if got := e.level(t, s, d[0].Key); got != 2 || reported != 2 || s.Skewed() != 2 || s.Dropped() != 0 {
		t.Fatalf("level %v, reported %d, skewed %d, dropped %d", got, reported, s.Skewed(), s.Dropped())
	}
}
