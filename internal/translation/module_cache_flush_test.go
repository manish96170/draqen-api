package translation_test

import (
	"context"
	"errors"
	"testing"

	"github.com/google/uuid"

	"github.com/manish96170/draqen-api/internal/translation"
)

type failTouch struct {
	translation.CacheStore
	fail bool
}

func (f *failTouch) Touch(ctx context.Context, ws uuid.UUID, h map[[32]byte]int) error {
	if f.fail {
		return errors.New("down")
	}
	return f.CacheStore.Touch(ctx, ws, h)
}

func TestFailedHitFlushIsRetried(t *testing.T) {
	c, mem, _, _ := newCache(t)
	ft := &failTouch{CacheStore: mem, fail: true}
	c2, _ := translation.NewCache(ft, translation.Limits{})
	_, _ = c2.Put(ctx, wsA, 90, []translation.CacheEntry{entry(1, true, "x")})
	_, _ = c2.Get(ctx, wsA, 90, [][32]byte{k(1)})
	if err := c2.FlushHits(ctx); err == nil {
		t.Fatal("flush error swallowed")
	}
	ft.fail = false
	if err := c2.FlushHits(ctx); err != nil || mem.Hits(wsA, k(1)) != 1 {
		t.Fatalf("hits lost after a failed flush: %v %d", err, mem.Hits(wsA, k(1)))
	}
	_ = c
}

func TestNewCacheAndBudgetRejectMissingDeps(t *testing.T) {
	if _, err := translation.NewCache(nil, translation.Limits{}); err == nil {
		t.Fatal("nil store accepted")
	}
	if _, err := translation.NewBudget(translation.BudgetDeps{}); err == nil {
		t.Fatal("empty deps accepted")
	}
	b, _, _, _ := newBudget(t, nil)
	if _, err := b.Reserve(ctx, uuid.Nil, translation.Provider{ID: "a"}, 1, nil); err == nil {
		t.Fatal("nil workspace accepted")
	}
	if _, err := b.Reserve(ctx, wsA, translation.Provider{ID: "a"}, -1, nil); err == nil {
		t.Fatal("negative amount accepted")
	}
}
