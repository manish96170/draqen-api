//go:build dbtest

package ratelimit_test

import (
	"context"
	"errors"
	"testing"
	"time"

	"github.com/manish96170/draqen-api/internal/platform/ids"
	"github.com/manish96170/draqen-api/internal/platform/ratelimit"
)

func three(batch string) []ratelimit.Delta {
	return []ratelimit.Delta{{Key: key(wsA, "1"), Cost: 1, Capacity: 1e6, Batch: batch}, {Key: key(wsA, "2"), Cost: 2, Capacity: 1e6, Batch: batch},
		{Key: key(wsB, "3"), Cost: 3, Capacity: 1e6, Batch: batch}}
}

// The receipts and every bucket of the flush commit in one transaction: a crash before commit leaves no level and no receipt, so the
// replay applies once; a lost acknowledgement leaves both, so the replay applies nothing.
func TestReceiptsCommitAtomicallyWithTheMerge(t *testing.T) {
	e := startPG(t)
	s, fp := e.store(t)
	fp.set(false, true)
	if _, err := s.Merge(bg, three("b")); !errors.Is(err, errBoom) {
		t.Fatalf("crash: %v", err)
	}
	if e.scalar(t, `SELECT count(*) FROM rate_limit_buckets`) != 0 || e.scalar(t, `SELECT count(*) FROM consumer_inbox WHERE consumer = 'ratelimit.merge'`) != 0 {
		t.Fatal("a rolled back flush left a bucket or a receipt")
	}
	fp.set(true, false)
	if _, err := s.Merge(bg, three("b")); !errors.Is(err, errBoom) {
		t.Fatalf("lost ack: %v", err)
	}
	e.ahead(t)
	m, err := s.Merge(bg, three("b"))
	if err != nil {
		t.Fatal(err)
	}
	if m[0].Level != 1 || m[1].Level != 2 || m[2].Level != 3 {
		t.Fatalf("replay returned %+v, want the stored levels, not a second application", m)
	}
	if n := e.scalar(t, `SELECT count(*) FROM consumer_inbox WHERE consumer = 'ratelimit.merge' AND workspace_id IS NULL`); n != 3 {
		t.Fatalf("%d receipts, want 3 (one per bucket of the batch, NULL workspace)", n)
	}
}

// Horizon: a UUIDv7 batch older than MaxBatchAge or dated beyond MaxClockSkew ahead is dropped and counted, never applied, and answered with the
// current levels; the receipt of any other batch answers for as long as its row exists (TestOpaqueAndFutureBatchesDedupeAfterAging).
func TestUntrustedBatchesAreDroppedAndCounted(t *testing.T) {
	e := startPG(t)
	s, _ := e.store(t)
	for _, at := range []time.Time{time.Now().Add(-ratelimit.MaxBatchAge - time.Minute), time.Now().Add(ratelimit.MaxClockSkew + time.Minute)} {
		if _, err := s.Merge(bg, three(ids.NewAt(at).String())); err != nil {
			t.Fatal(err)
		}
		row := ratelimit.UsageRow{Workspace: wsA, Hour: time.Now(), CredKind: "api_key", CredID: wsB, Endpoint: "GET /x", Requests: 1, Batch: ids.NewAt(at).String()}
		if err := s.AddUsage(bg, []ratelimit.UsageRow{row}); err != nil {
			t.Fatal(err)
		}
	}
	if e.scalar(t, `SELECT count(*) FROM rate_limit_buckets`) != 0 || len(usageRows(t, e)) != 0 {
		t.Fatal("a dropped batch wrote")
	}
	if n := s.Dropped(); n != 8 {
		t.Fatalf("dropped %d, want 8 (3 deltas and 1 usage row, twice)", n)
	}
	fresh := ids.NewAt(time.Now().Add(-ratelimit.MaxBatchAge + time.Minute)).String()
	if _, err := s.Merge(bg, three(fresh)); err != nil || e.scalar(t, `SELECT count(*) FROM rate_limit_buckets`) != 3 {
		t.Fatalf("a batch inside the window must apply: %v", err)
	}
}

// A call that waits for a lock stops at its deadline or cancellation with that error, applies nothing, and the replay of the same batch applies once.
func TestCancellationWhileWaitingForALock(t *testing.T) {
	e := startPG(t)
	s, _ := e.store(t)
	k := key(wsA, "c")
	if _, err := s.Merge(bg, []ratelimit.Delta{{Key: k, Cost: 1, Capacity: 1e6, Batch: "seed"}}); err != nil {
		t.Fatal(err)
	}
	e.ahead(t)
	tx, err := e.admin.Begin(bg)
	if err != nil {
		t.Fatal(err)
	}
	if _, err := tx.Exec(bg, `SELECT 1 FROM rate_limit_buckets FOR UPDATE`); err != nil {
		t.Fatal(err)
	}
	d := []ratelimit.Delta{{Key: k, Cost: 5, Capacity: 1e6, Batch: "w"}}
	ctx, cancel := context.WithTimeout(bg, 400*time.Millisecond)
	start := time.Now()
	_, err = s.Merge(ctx, d)
	cancel()
	if !errors.Is(err, context.DeadlineExceeded) || time.Since(start) > 5*time.Second {
		t.Fatalf("deadline: %v after %v", err, time.Since(start))
	}
	cctx, stop := context.WithCancel(bg)
	time.AfterFunc(200*time.Millisecond, stop)
	if _, err = s.Merge(cctx, d); !errors.Is(err, context.Canceled) {
		t.Fatalf("cancel: %v", err)
	}
	if err := tx.Rollback(bg); err != nil {
		t.Fatal(err)
	}
	if e.scalar(t, `SELECT count(*) FROM consumer_inbox WHERE consumer = 'ratelimit.merge'`) != 1 {
		t.Fatal("a cancelled call left a receipt")
	}
	for i := 0; i < 2; i++ {
		if _, err := s.Merge(bg, d); err != nil {
			t.Fatal(err)
		}
	}
	if got := e.level(t, s, k); got != 6 {
		t.Fatalf("level %v, want 6 (1 + 5 once)", got)
	}
}
