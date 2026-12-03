//go:build dbtest

package ratelimit_test

import (
	"context"
	"fmt"
	"sync"
	"testing"
	"time"

	"github.com/manish96170/draqen-api/internal/platform/ratelimit"
)

// ahead keeps the buckets from leaking while a test counts: the definer never moves updated_at back and a negative age leaks nothing.
func (e env) ahead(t testing.TB) {
	t.Helper()
	e.exec(t, `UPDATE rate_limit_buckets SET updated_at = now() + interval '1 day'`)
}

func (e env) level(t testing.TB, s *ratelimit.PgStore, k ratelimit.BucketKey) float64 {
	t.Helper()
	m, err := s.Merge(bg, []ratelimit.Delta{{Key: k, Capacity: 1e6}})
	if err != nil || len(m) != 1 {
		t.Fatal(m, err)
	}
	return m[0].Level
}

func parallel(n int, fn func(i int) error) []error {
	errs := make([]error, n)
	var wg sync.WaitGroup
	for i := 0; i < n; i++ {
		wg.Add(1)
		go func() { defer wg.Done(); errs[i] = fn(i) }()
	}
	wg.Wait()
	return errs
}

func noErr(t testing.TB, errs []error) {
	t.Helper()
	for _, err := range errs {
		if err != nil {
			t.Fatal(err)
		}
	}
}

// Many writers, one key: no lost update.
func TestConcurrentMergesOfOneKeyLoseNothing(t *testing.T) {
	e := startPG(t)
	s, _ := e.store(t)
	k := key(wsA, "hot")
	if _, err := s.Merge(bg, []ratelimit.Delta{{Key: k, Cost: 0, Capacity: 1e6, Batch: "init"}}); err != nil {
		t.Fatal(err)
	}
	e.ahead(t)
	noErr(t, parallel(40, func(i int) error {
		_, err := s.Merge(bg, []ratelimit.Delta{{Key: k, Cost: 1, Capacity: 1e6, Batch: fmt.Sprint("b", i)}})
		return err
	}))
	if got := e.level(t, s, k); got != 40 {
		t.Fatalf("level %v, want 40", got)
	}
}

// Overlapping key sets in opposite orders, in one transaction each: the sorted lock order means no deadlock (40P01) and no timeout.
func TestOverlappingKeySetsInOppositeOrdersDoNotDeadlock(t *testing.T) {
	e := startPG(t)
	s, _ := e.store(t)
	var up, down []ratelimit.Delta
	for i := 0; i < 16; i++ {
		d := ratelimit.Delta{Key: key(wsA, fmt.Sprint("k", i)), Cost: 1, Capacity: 1e6}
		up, down = append(up, d), append([]ratelimit.Delta{d}, down...)
	}
	if _, err := s.Merge(bg, up); err != nil {
		t.Fatal(err)
	}
	e.ahead(t)
	ctx, cancel := context.WithTimeout(bg, 60*time.Second)
	defer cancel()
	noErr(t, parallel(24, func(i int) error {
		ds := up
		if i%2 == 1 {
			ds = down
		}
		for round := 0; round < 5; round++ {
			cp := append([]ratelimit.Delta(nil), ds...)
			for j := range cp {
				cp[j].Batch = fmt.Sprint("r", i, "-", round)
			}
			if _, err := s.Merge(ctx, cp); err != nil {
				return err
			}
		}
		return nil
	}))
	for i := 0; i < 16; i++ {
		if got := e.level(t, s, key(wsA, fmt.Sprint("k", i))); got != 121 {
			t.Fatalf("key %d: %v, want 121 (1 + 24 workers x 5 batches)", i, got)
		}
	}
}

// The same batch replayed concurrently applies once: the check and the insert of the receipt are ordered by the bucket's advisory lock.
// Eight rounds, each released together, so the race window is hit and not left to luck.
func TestConcurrentReplayOfOneBatchAppliesOnce(t *testing.T) {
	e := startPG(t)
	s, _ := e.store(t)
	for round := 0; round < 8; round++ {
		k, batch := key(wsA, fmt.Sprint("dup", round)), fmt.Sprint("same", round)
		start := make(chan struct{})
		go func() { time.Sleep(200 * time.Millisecond); close(start) }()
		noErr(t, parallel(16, func(int) error {
			<-start
			_, err := s.Merge(bg, []ratelimit.Delta{{Key: k, Cost: 5, Capacity: 1e6, Batch: batch}})
			return err
		}))
		e.ahead(t)
		if got := e.level(t, s, k); got != 5 {
			t.Fatalf("round %d: level %v, want 5: the batch was applied more than once", round, got)
		}
	}
	if n := e.scalar(t, `SELECT count(*) FROM consumer_inbox WHERE consumer = 'ratelimit.merge'`); n != 8 {
		t.Fatalf("%d receipts, want 8", n)
	}
}
