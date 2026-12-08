package translation_test

import (
	"context"
	"errors"
	"testing"

	"github.com/google/uuid"

	"github.com/manish96170/draqen-api/internal/translation"
)

type downStore struct{ translation.CacheStore }

func (downStore) Touch(context.Context, uuid.UUID, map[[32]byte]int) error { return errors.New("down") }

func TestHitBufferIsBoundedWhileTheStoreIsDown(t *testing.T) {
	_, mem, _, _ := newCache(t)
	c, _ := translation.NewCache(downStore{mem}, translation.Limits{})
	var keys [][32]byte
	var es []translation.CacheEntry
	n := translation.MaxBufferedHits + 500
	for i := 0; i < n; i++ {
		keys, es = append(keys, k(i)), append(es, entry(i, true, "t"))
	}
	_, _ = c.Put(ctx, wsA, 90, es)
	if got, _ := c.Get(ctx, wsA, 90, keys); len(got) != n {
		t.Fatalf("get returned %d", len(got))
	}
	if c.DroppedHits() != 500 {
		t.Fatalf("dropped = %d, want 500", c.DroppedHits())
	}
	_ = c.FlushHits(ctx)
	if c.DroppedHits() != 500 {
		t.Fatal("a failed flush must not lose more than the cap")
	}
}

func TestPurgeRejectsBadArguments(t *testing.T) {
	c, mem, _, _ := newCache(t)
	for _, a := range [][2]int{{-1, 10}, {30, 0}, {30, -5}} {
		if _, err := c.Purge(ctx, wsA, a[0], a[1]); !errors.Is(err, translation.ErrBadPurge) {
			t.Errorf("%v: %v", a, err)
		}
		if _, err := mem.Purge(ctx, wsA, a[0], a[1]); !errors.Is(err, translation.ErrBadPurge) {
			t.Errorf("mem %v: %v", a, err)
		}
	}
}

// At idleDays 0 an entry written at the current instant is idle (Postgres: last_hit_at > now() - 0 is false, purge uses <=).
func TestMemCacheMatchesPostgresAtZeroIdleDays(t *testing.T) {
	_, mem, _, _ := newCache(t)
	_ = mem.Put(ctx, wsA, []translation.CacheEntry{entry(1, true, "x")})
	if got, _ := mem.GetMany(ctx, wsA, [][32]byte{k(1)}, 0); len(got) != 0 {
		t.Fatal("served at idleDays 0")
	}
	if n, _ := mem.Purge(ctx, wsA, 0, 10); n != 1 {
		t.Fatalf("purged %d", n)
	}
}
