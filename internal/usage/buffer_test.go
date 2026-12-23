package usage

import (
	"sync"
	"testing"

	"github.com/google/uuid"
)

func ck(i int) cellKey {
	return cellKey{ws: uuid.MustParse("00000000-0000-4000-8000-000000000001"), metric: "api_requests", dim: dimName(i), period: 1}
}

// Concurrent first writes of distinct keys must never admit more than max.
func TestKeyCapHoldsUnderConcurrentFirstWrites(t *testing.T) {
	const max = 100
	b := newBuffer(max, 1<<30)
	var wg sync.WaitGroup
	for g := 0; g < 32; g++ {
		wg.Add(1)
		go func() {
			defer wg.Done()
			for i := 0; i < 500; i++ {
				b.add(ck(i), 1)
			}
		}()
	}
	wg.Wait()
	if n := b.keys.Load(); n != max {
		t.Fatalf("admitted %d keys, cap %d", n, max)
	}
	var got int64
	for _, c := range b.drain() {
		got += c.v
	}
	if got != int64(32*max) { // every goroutine counted each admitted key once
		t.Fatalf("increments of admitted keys = %d, want %d", got, 32*max)
	}
	if b.dropped.Load() != int64(32*500-32*max) {
		t.Fatalf("dropped = %d", b.dropped.Load())
	}
}

// A failed flush restores its cells even when new keys took the slots meanwhile: admitted increments (the exact-sensitive ones included)
// are never dropped; the overflow is counted and new keys stay refused until a flush drains it.
func TestRestoreNeverDropsAdmittedCells(t *testing.T) {
	b := newBuffer(3, 1<<30)
	for i := 0; i < 3; i++ {
		b.add(ck(i), 10)
	}
	failed := b.drain()
	for i := 10; i < 13; i++ { // new keys fill the buffer while the flush is in flight
		b.add(ck(i), 1)
	}
	b.restore(failed)
	if b.spilled.Load() != 3 || b.keys.Load() != 6 {
		t.Fatalf("spilled=%d keys=%d", b.spilled.Load(), b.keys.Load())
	}
	if b.add(ck(99), 1); b.dropped.Load() != 1 {
		t.Fatal("a new key must be refused while over the cap")
	}
	sum := int64(0)
	for _, c := range b.drain() {
		sum += c.v
	}
	if sum != 33 {
		t.Fatalf("sum = %d, want 33 (30 restored + 3 new)", sum)
	}
	if b.add(ck(99), 1); b.keys.Load() != 1 || b.dropped.Load() != 1 {
		t.Fatal("after the drain new keys are admitted again")
	}
}

// Restore merges into a key that is already back in the buffer without counting a second slot.
func TestRestoreMergesExistingKey(t *testing.T) {
	b := newBuffer(2, 1<<30)
	b.add(ck(1), 5)
	failed := b.drain()
	b.add(ck(1), 2)
	b.restore(failed)
	b.settle()
	if b.keys.Load() != 1 || b.peek(ck(1)) != 7 {
		t.Fatalf("keys=%d value=%d", b.keys.Load(), b.peek(ck(1)))
	}
}
